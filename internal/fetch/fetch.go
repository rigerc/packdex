// Package fetch downloads files in parallel into a verified, content-addressed
// cache shared by all packs of a user.
package fetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"
	"golang.org/x/sync/singleflight"

	"github.com/rigerc/packdex/internal/model"
)

const (
	defaultConcurrency = 8
	// bodyAttempts is how often a body is downloaded before its failure counts.
	bodyAttempts = 2
)

// Opener starts the download of a file. platform.Platform satisfies it.
type Opener interface {
	Open(ctx context.Context, f model.FileRef) (io.ReadCloser, error)
}

// Preparer is an Opener that can look up many files in a few requests before
// they are opened one by one. It reports no failure: Open does.
type Preparer interface {
	Prepare(ctx context.Context, files []model.FileRef)
}

// Options configures a Fetcher.
type Options struct {
	CacheDir    string
	Concurrency int // files FetchAll downloads at once; default 8
	Openers     map[model.Source]Opener
	PackDir     string // resolves local files; "" when there is no pack
	// ManualDir holds jars the user downloaded by hand; matched by hash, or by
	// name and size when no hash is known.
	ManualDir string
}

// Result is a verified cached file. Hashes are complete.
type Result struct {
	Path   string // inside the cache; read-only for callers
	Hashes model.Hashes
	Size   int64
}

// Fetcher downloads and verifies files.
type Fetcher struct {
	opts    Options
	flights singleflight.Group
	now     func() time.Time // times progress reports
}

// flight is what one shared fetch produced, and for which source.
type flight struct {
	source model.Source
	result Result
}

// New builds a Fetcher.
func New(opts Options) *Fetcher {
	if opts.Concurrency <= 0 {
		opts.Concurrency = defaultConcurrency
	}
	return &Fetcher{opts: opts, flights: singleflight.Group{}, now: time.Now}
}

// Fetch returns one verified file. A size or hash mismatch is CodeIntegrity and
// never enters the cache.
func (f *Fetcher) Fetch(ctx context.Context, ref model.FileRef) (Result, error) {
	return f.one(ctx, ref, nil)
}

// one is Fetch with read, which hears how much of the file was read if this
// call is the one that reads it. It may be nil.
func (f *Fetcher) one(ctx context.Context, ref model.FileRef, read func(int64)) (Result, error) {
	ref, err := f.check(ref)
	if err != nil {
		return noResult(), err
	}
	key := flightKey(ref)
	for {
		if err := ctx.Err(); err != nil {
			return noResult(), err
		}
		var leader atomic.Bool
		// singleflight.Group.DoChan sets the signature.
		done := f.flights.DoChan(key, func() (any, error) {
			leader.Store(true)
			res, err := f.fetch(ctx, ref, read)
			return flight{source: ref.Source, result: res}, err
		})
		var shared singleflight.Result
		select {
		case shared = <-done:
		case <-ctx.Done():
			// Our own download stops by itself; wait so that nothing writes to
			// the cache after we returned.
			if leader.Load() {
				<-done
			}
			return noResult(), ctx.Err()
		}
		got, ok := shared.Val.(flight)
		if !ok {
			return noResult(), fmt.Errorf("fetch %s: unexpected shared result", label(ref))
		}
		// Another source may still have the file, and someone else's
		// cancellation is not ours.
		cancelled := errors.Is(shared.Err, context.Canceled) || errors.Is(shared.Err, context.DeadlineExceeded)
		if leader.Load() || shared.Err == nil || (got.source == ref.Source && !cancelled) {
			return got.result, shared.Err
		}
	}
}

// Cached is Fetch for a file that needs no download: one in the cache or, for a
// local file, in the pack.
func (f *Fetcher) Cached(ctx context.Context, ref model.FileRef) (Result, bool) {
	ref, err := f.check(ref)
	if err != nil {
		return noResult(), false
	}
	if ref.Source == model.Local {
		res, err := f.local(ctx, ref, nil)
		return res, err == nil
	}
	return f.cached(ref)
}

// FetchAll downloads every file, keyed like the input. It tries all files and
// reports every failure in one error whose Entries are the failed keys.
func (f *Fetcher) FetchAll(ctx context.Context, files map[string]model.FileRef) (map[string]Result, error) {
	return f.FetchAllProgress(ctx, files, nil)
}

// FetchAllProgress is FetchAll that tells report how far it is: at the start,
// when a file was fetched, and while files are read at most every 100 ms. The
// calls come one at a time from another goroutine, do not hold up the
// downloads, and have all returned when FetchAllProgress returns. report may be
// nil.
func (f *Fetcher) FetchAllProgress(ctx context.Context, files map[string]model.FileRef, report func(Progress)) (map[string]Result, error) {
	keys := slices.Sorted(maps.Keys(files))
	progress := f.newTracker(report, files)
	defer progress.close()
	f.prepare(ctx, keys, files)
	results := make([]Result, len(keys))
	errs := make([]error, len(keys))
	// Not errgroup.WithContext: one failure must not stop the others.
	var group errgroup.Group
	group.SetLimit(f.opts.Concurrency)
	for i, key := range keys {
		group.Go(func() error {
			results[i], errs[i] = f.one(ctx, files[key], progress.reader(i))
			if errs[i] == nil {
				progress.finished(i, results[i].Size)
			}
			return nil
		})
	}
	_ = group.Wait() // every failure is kept in errs
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	out := make(map[string]Result, len(keys))
	var failed, messages, hints []string
	var code model.Code
	for i, key := range keys {
		if errs[i] == nil {
			out[key] = results[i]
			continue
		}
		current := model.CodeOf(errs[i])
		if len(failed) == 0 {
			code = current
		} else if code != current {
			code = model.CodeNetwork
		}
		failed = append(failed, key)
		messages = append(messages, key+": "+errs[i].Error())
		var structured *model.Error
		if errors.As(errs[i], &structured) && structured.Hint != "" && !slices.Contains(hints, structured.Hint) {
			hints = append(hints, structured.Hint)
		}
	}
	if len(failed) == 0 {
		return out, nil
	}
	return nil, &model.Error{
		Code:    code,
		Message: fmt.Sprintf("cannot fetch %d of %d files: %s", len(failed), len(keys), strings.Join(messages, "; ")),
		Hint:    strings.Join(hints, "\n"),
		Entries: failed,
		Err:     nil,
	}
}

// prepare tells each opener which files it will be asked for.
func (f *Fetcher) prepare(ctx context.Context, keys []string, files map[string]model.FileRef) {
	wanted := map[model.Source][]model.FileRef{}
	for _, key := range keys {
		ref := files[key]
		if _, ok := f.opts.Openers[ref.Source].(Preparer); !ok {
			continue
		}
		if _, ok := f.Cached(ctx, ref); !ok {
			wanted[ref.Source] = append(wanted[ref.Source], ref)
		}
	}
	for source, refs := range wanted {
		if p, ok := f.opts.Openers[source].(Preparer); ok {
			p.Prepare(ctx, refs)
		}
	}
}

func (f *Fetcher) fetch(ctx context.Context, ref model.FileRef, read func(int64)) (Result, error) {
	if err := ctx.Err(); err != nil {
		return noResult(), err
	}
	// A local file is read every time, so that a changed or missing one is
	// noticed even when the old content is still cached.
	if ref.Source == model.Local {
		return f.local(ctx, ref, read)
	}
	if res, ok := f.cached(ref); ok {
		return res, nil
	}
	if res, ok, err := f.manual(ctx, ref, read); ok || err != nil {
		return res, err
	}
	return f.download(ctx, ref, read)
}

func (f *Fetcher) download(ctx context.Context, ref model.FileRef, read func(int64)) (Result, error) {
	opener, ok := f.opts.Openers[ref.Source]
	if !ok {
		return noResult(), &model.Error{
			Code:    model.CodeInternal,
			Message: fmt.Sprintf("no downloader for %s, needed by source %q", label(ref), ref.Source),
			Hint:    "report this as a bug",
			Entries: nil,
			Err:     nil,
		}
	}
	for attempt := 1; ; attempt++ {
		body, err := opener.Open(ctx, ref)
		if err != nil {
			return noResult(), openError(ctx, ref, err)
		}
		res, again, err := f.ingest(ctx, ref, body, read)
		_ = body.Close() // the content is already verified or rejected
		if err == nil || !again || attempt >= bodyAttempts || ctx.Err() != nil {
			return res, err
		}
	}
}

// openError keeps structured errors, whose hints tell the user what to do.
func openError(ctx context.Context, ref model.FileRef, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	var structured *model.Error
	if errors.As(err, &structured) {
		return err
	}
	return &model.Error{
		Code:    model.CodeNetwork,
		Message: "cannot download " + label(ref),
		Hint:    "try again later",
		Entries: nil,
		Err:     withoutURL(err),
	}
}

// withoutURL drops the request URL, whose query may hold a signature.
func withoutURL(err error) error {
	var wrapped *url.Error
	if errors.As(err, &wrapped) {
		return wrapped.Err
	}
	return err
}

func (f *Fetcher) local(ctx context.Context, ref model.FileRef, read func(int64)) (Result, error) {
	if f.opts.PackDir == "" {
		return noResult(), &model.Error{
			Code:    model.CodePackNotFound,
			Message: "no pack folder to read the local file " + label(ref) + " from",
			Hint:    "run the command inside a pack",
			Entries: nil,
			Err:     nil,
		}
	}
	path, err := model.SafeJoin(f.opts.PackDir, ref.Path)
	if err != nil {
		return noResult(), err
	}
	file, err := openRegular(path)
	if err != nil {
		code := model.CodeInternal
		if errors.Is(err, fs.ErrNotExist) {
			code = model.CodeNotFound
		}
		return noResult(), &model.Error{
			Code:    code,
			Message: "cannot read the local file " + ref.Path,
			Hint:    "restore the file in the pack folder or remove its entry",
			Entries: nil,
			Err:     err,
		}
	}
	defer func() { _ = file.Close() }() // read-only
	res, _, err := f.ingest(ctx, ref, file, read)
	return res, err
}

// openRegular refuses devices and pipes, which could block forever.
func openRegular(path string) (*os.File, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	return os.Open(path) //nolint:gosec // reading a file the pack or the user names is the purpose
}

// check validates what ends up in cache paths and normalizes hashes.
func (f *Fetcher) check(ref model.FileRef) (model.FileRef, error) {
	if f.opts.CacheDir == "" {
		return ref, &model.Error{
			Code:    model.CodeInternal,
			Message: "no cache folder configured",
			Hint:    "set cache_dir in config.toml",
			Entries: nil,
			Err:     nil,
		}
	}
	ref.Hashes.SHA1 = strings.ToLower(ref.Hashes.SHA1)
	ref.Hashes.SHA512 = strings.ToLower(ref.Hashes.SHA512)
	if !validHex(ref.Hashes.SHA1, 40) || !validHex(ref.Hashes.SHA512, 128) {
		return ref, &model.Error{
			Code:    model.CodeIntegrity,
			Message: "malformed hash recorded for " + label(ref),
			Hint:    "regenerate the lock",
			Entries: nil,
			Err:     nil,
		}
	}
	return ref, nil
}

func validHex(s string, length int) bool {
	return s == "" || (len(s) == length && strings.Trim(s, "0123456789abcdef") == "")
}

func flightKey(ref model.FileRef) string {
	local := ""
	if ref.Source == model.Local {
		local = ref.Path
	}
	switch {
	case ref.Hashes.SHA512 != "":
		return fmt.Sprintf("%q %q %d", local, ref.Hashes.SHA512, ref.Size)
	case ref.Hashes.SHA1 != "":
		return fmt.Sprintf("%q sha1 %q %d %d", local, ref.Hashes.SHA1, ref.Size, ref.Hashes.Fingerprint)
	default:
		return fmt.Sprintf("%q", []string{
			local, string(ref.Source), ref.ProjectID, ref.FileID, ref.Repo, ref.Tag, ref.URL,
			ref.Filename, fmt.Sprint(ref.Size, ref.Hashes.Fingerprint),
		})
	}
}

// label names a file in messages without using its URL.
func label(ref model.FileRef) string {
	switch {
	case ref.Filename != "":
		return ref.Filename
	case ref.Path != "":
		return ref.Path
	default:
		return fmt.Sprintf("%s file %s/%s", ref.Source, ref.ProjectID, ref.FileID)
	}
}

func noResult() Result {
	return Result{Path: "", Hashes: model.Hashes{SHA1: "", SHA512: "", Fingerprint: 0}, Size: 0}
}
