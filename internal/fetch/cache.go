package fetch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rigerc/packdex/internal/jar"
	"github.com/rigerc/packdex/internal/model"
)

// The cache holds files/<aa>/<sha512> with a .json sidecar, index/ entries that
// map other identifiers to a sha512, and tmp/ for downloads in progress. Every
// write is a rename, so processes can share it.

// maxUnknownSize bounds a download whose size was never recorded.
const maxUnknownSize = 4 << 30

// meta lets an unchanged cached file be used without hashing it again.
type meta struct {
	Size        int64  `json:"size"`
	Modified    int64  `json:"modified"` // Unix nanoseconds
	SHA1        string `json:"sha1"`
	Fingerprint uint32 `json:"fingerprint"`
}

func (f *Fetcher) blob(sha512 string) string {
	return filepath.Join(f.opts.CacheDir, "files", sha512[:2], sha512)
}

// stored returns the cached file with this sha512 if it is still intact.
func (f *Fetcher) stored(sha512 string) (Result, bool) {
	path := f.blob(sha512)
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return noResult(), false
	}
	var m meta
	data, err := os.ReadFile(path + ".json") //nolint:gosec // path is built from a validated hash
	if err == nil && json.Unmarshal(data, &m) == nil && validHex(m.SHA1, 40) && m.SHA1 != "" {
		if m.Size != info.Size() {
			return noResult(), false
		}
		if m.Modified == info.ModTime().UnixNano() {
			hashes := model.Hashes{SHA1: m.SHA1, SHA512: sha512, Fingerprint: m.Fingerprint}
			return Result{Path: path, Hashes: hashes, Size: m.Size}, true
		}
	}
	hashes, size, err := jar.HashFile(path)
	if err != nil || hashes.SHA512 != sha512 {
		return noResult(), false
	}
	res := Result{Path: path, Hashes: hashes, Size: size}
	f.writeMeta(res)
	return res, true
}

// writeMeta is best effort: without it the file is hashed again on next use.
func (f *Fetcher) writeMeta(res Result) {
	info, err := os.Stat(res.Path)
	if err != nil {
		return
	}
	data, err := json.Marshal(meta{
		Size:        res.Size,
		Modified:    info.ModTime().UnixNano(),
		SHA1:        res.Hashes.SHA1,
		Fingerprint: res.Hashes.Fingerprint,
	})
	if err == nil {
		f.writeAtomic(res.Path+".json", data)
	}
}

// indexPaths are the other names under which ref can be found again.
func (f *Fetcher) indexPaths(ref model.FileRef) []string {
	var paths []string
	if ref.Hashes.SHA1 != "" {
		paths = append(paths, filepath.Join(f.opts.CacheDir, "index", "sha1", ref.Hashes.SHA1))
	}
	// CurseForge IDs are decimal and a file ID never changes its content.
	if ref.Source == model.CurseForge && digits(ref.ProjectID) && digits(ref.FileID) {
		paths = append(paths, filepath.Join(f.opts.CacheDir, "index", "curseforge", ref.ProjectID+"-"+ref.FileID))
	}
	return paths
}

func digits(s string) bool { return s != "" && strings.Trim(s, "0123456789") == "" }

// remember indexes a verified file. Losing an entry only costs a download.
func (f *Fetcher) remember(ref model.FileRef, res Result) {
	ref.Hashes.SHA1 = res.Hashes.SHA1
	for _, path := range f.indexPaths(ref) {
		f.writeAtomic(path, []byte(res.Hashes.SHA512))
	}
}

func (f *Fetcher) cached(ref model.FileRef) (Result, bool) {
	var candidates []string
	if ref.Hashes.SHA512 != "" {
		candidates = []string{ref.Hashes.SHA512}
	} else {
		for _, path := range f.indexPaths(ref) {
			data, err := os.ReadFile(path) //nolint:gosec // path is built from a validated hash or numeric IDs
			if sum := string(data); err == nil && sum != "" && validHex(sum, 128) {
				candidates = append(candidates, sum)
			}
		}
	}
	for _, sum := range candidates {
		res, ok := f.stored(sum)
		if ok && mismatch(ref, res.Hashes, res.Size) == "" {
			f.remember(ref, res)
			return res, true
		}
	}
	return noResult(), false
}

// mismatch says why content is not the file ref describes, or "". sha512
// decides when known; sha1 and the fingerprint only stand in for it.
func mismatch(ref model.FileRef, got model.Hashes, size int64) string {
	want := ref.Hashes
	switch {
	case ref.Size > 0 && size != ref.Size:
		return fmt.Sprintf("size is %d bytes, expected %d", size, ref.Size)
	case want.SHA512 != "":
		if got.SHA512 != want.SHA512 {
			return "sha512 differs"
		}
	case want.SHA1 != "" && got.SHA1 != want.SHA1:
		return "sha1 differs"
	case want.Fingerprint != 0 && got.Fingerprint != want.Fingerprint:
		return "fingerprint differs"
	}
	return ""
}

// manual looks for a file the user downloaded by hand.
func (f *Fetcher) manual(ctx context.Context, ref model.FileRef, read func(int64)) (Result, bool, error) {
	if f.opts.ManualDir == "" {
		return noResult(), false, nil
	}
	entries, err := os.ReadDir(f.opts.ManualDir)
	if errors.Is(err, fs.ErrNotExist) {
		return noResult(), false, nil
	}
	if err != nil {
		return noResult(), false, &model.Error{
			Code:    model.CodeInternal,
			Message: "cannot read the manual download folder " + f.opts.ManualDir,
			Hint:    "check the folder and its permissions",
			Entries: nil,
			Err:     err,
		}
	}
	// The expected name goes first; browsers often rename, so hashes decide.
	slices.SortStableFunc(entries, func(a, b os.DirEntry) int {
		switch ref.Filename {
		case a.Name():
			return -1
		case b.Name():
			return 1
		default:
			return 0
		}
	})
	hashless := ref.Hashes.SHA1 == "" && ref.Hashes.SHA512 == "" && ref.Hashes.Fingerprint == 0
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return noResult(), false, err
		}
		if hashless && (e.Name() != ref.Filename || ref.Size <= 0) {
			continue
		}
		path := filepath.Join(f.opts.ManualDir, e.Name())
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || (ref.Size > 0 && info.Size() != ref.Size) {
			continue
		}
		if !hashless {
			hashes, size, err := jar.HashFile(path)
			if err != nil || mismatch(ref, hashes, size) != "" {
				continue
			}
		}
		file, err := openRegular(path)
		if err != nil {
			continue
		}
		res, _, err := f.ingest(ctx, ref, file, read)
		_ = file.Close() // read-only
		return res, err == nil, err
	}
	return noResult(), false, nil
}

// source records why reading failed, which the hasher would report as its own
// error, stops at cancellation and tells read, if set, how much was read.
type source struct {
	ctx  context.Context
	r    io.Reader
	err  error
	read func(int64)
	n    int64
}

func (s *source) Read(p []byte) (int, error) {
	if err := s.ctx.Err(); err != nil {
		s.err = err
		return 0, err
	}
	n, err := s.r.Read(p)
	if s.read != nil && n > 0 {
		s.n += int64(n)
		s.read(s.n)
	}
	if err != nil && !errors.Is(err, io.EOF) {
		s.err = err
	}
	return n, err
}

// sink records why writing failed.
type sink struct {
	w   io.Writer
	err error
}

func (s *sink) Write(p []byte) (int, error) {
	n, err := s.w.Write(p)
	if err != nil {
		s.err = err
	}
	return n, err
}

// ingest copies body into the cache if it is the file ref describes. again
// reports that another download could succeed.
func (f *Fetcher) ingest(ctx context.Context, ref model.FileRef, body io.Reader, read func(int64)) (res Result, again bool, err error) {
	dir := filepath.Join(f.opts.CacheDir, "tmp")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return noResult(), false, cacheError(err)
	}
	tmp, err := os.CreateTemp(dir, "download-*")
	if err != nil {
		return noResult(), false, cacheError(err)
	}
	// Both are no-ops once the file was closed and moved into place.
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()

	limit := ref.Size
	if limit <= 0 {
		limit = maxUnknownSize
	}
	// One byte more than expected is enough to know the body is too long.
	in := &source{ctx: ctx, r: io.LimitReader(body, limit+1), err: nil, read: read, n: 0}
	out := &sink{w: tmp, err: nil}
	hashes, size, err := jar.HashAll(io.TeeReader(in, out))
	switch {
	case ctx.Err() != nil:
		return noResult(), false, ctx.Err()
	case out.err != nil:
		return noResult(), false, cacheError(out.err)
	case in.err != nil:
		return noResult(), true, &model.Error{
			Code:    model.CodeNetwork,
			Message: "download of " + label(ref) + " was interrupted",
			Hint:    "try again",
			Entries: nil,
			Err:     withoutURL(in.err),
		}
	case err != nil:
		return noResult(), false, err
	}
	why := mismatch(ref, hashes, size)
	switch {
	case size <= limit:
	case ref.Size > 0:
		why = fmt.Sprintf("content is longer than the expected %d bytes", ref.Size)
	default:
		why = fmt.Sprintf("content is larger than %d bytes", limit)
	}
	if why != "" {
		return noResult(), true, &model.Error{
			Code:    model.CodeIntegrity,
			Message: label(ref) + " does not match its record: " + why,
			Hint:    "the file may have been replaced or damaged; try again, or update the entry",
			Entries: nil,
			Err:     nil,
		}
	}
	res = Result{Path: f.blob(hashes.SHA512), Hashes: hashes, Size: size}
	if err := f.publish(tmp, res); err != nil {
		return noResult(), false, cacheError(err)
	}
	f.remember(ref, res)
	return res, false, nil
}

// publish moves a verified temporary file into its content address.
func (f *Fetcher) publish(tmp *os.File, res Result) error {
	if _, ok := f.stored(res.Hashes.SHA512); ok {
		return nil
	}
	// Installed files may be links to the cache, so they need normal modes.
	if err := errors.Join(tmp.Chmod(0o644), tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(res.Path), 0o750); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), res.Path); err != nil {
		// Windows refuses to replace an open file, which another process may
		// just have published.
		if _, ok := f.stored(res.Hashes.SHA512); ok {
			return nil
		}
		return err
	}
	f.writeMeta(res)
	return nil
}

// writeAtomic is used only for data that can be rebuilt, so failures are dropped.
func (f *Fetcher) writeAtomic(path string, data []byte) {
	if os.MkdirAll(filepath.Dir(path), 0o750) != nil {
		return
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "tmp-*")
	if err != nil {
		return
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if werr != nil || cerr != nil || os.Rename(tmp.Name(), path) != nil {
		_ = os.Remove(tmp.Name())
	}
}

func cacheError(err error) error {
	return &model.Error{
		Code:    model.CodeInternal,
		Message: "cannot write to the download cache",
		Hint:    "check free disk space and the permissions of the cache folder",
		Entries: nil,
		Err:     err,
	}
}
