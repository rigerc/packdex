package game

import (
	"context"
	"crypto/sha1" //nolint:gosec // Mojang publishes SHA-1 for its files, nothing stronger
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/sync/errgroup"

	"github.com/rigerc/packdex/internal/model"
)

// prepareDownload is one file to get. Its path is relative to the game folder,
// with forward slashes.
type prepareDownload struct {
	path, url, sha1 string
	size            int64
}

// preparedFile is a file that a prepared version needs.
type preparedFile struct {
	path string
	size int64
}

// download gets the files that are missing or wrong, several at once. Files with
// the same path are one.
func (p *preparation) download(ctx context.Context, stage PrepareStage, items []prepareDownload) ([]preparedFile, error) {
	seen := make(map[string]string, len(items))
	unique := make([]prepareDownload, 0, len(items))
	total := int64(0)
	for _, item := range items {
		if sum, ok := seen[item.path]; ok {
			if sum != item.sha1 {
				return nil, prepareDataError(nil, "Minecraft's data names two different files "+item.path)
			}
			continue
		}
		seen[item.path] = item.sha1
		unique = append(unique, item)
		total += item.size
	}
	p.progress.start(stage, len(unique), total)

	limit := p.q.Concurrency
	if limit <= 0 {
		limit = prepareConcurrency
	}
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(limit)
	for _, item := range unique {
		if groupCtx.Err() != nil {
			break
		}
		group.Go(func() error { return p.get(groupCtx, item) })
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	files := make([]preparedFile, 0, len(unique))
	for _, item := range unique {
		files = append(files, preparedFile{path: item.path, size: item.size})
	}
	return files, nil
}

// get keeps a file that is right, or else downloads it, trying twice.
func (p *preparation) get(ctx context.Context, item prepareDownload) error {
	target, err := p.join(item.path)
	if err != nil {
		return err
	}
	if fileMatches(target, item.size, item.sha1) {
		p.progress.done(item.size)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(target), prepareDirMode); err != nil {
		return prepareIOError(err, "cannot create a folder for "+item.path)
	}
	counted := int64(0) // by all attempts
	count := func(read int64) {
		if read > counted {
			p.progress.read(read - counted)
			counted = read
		}
	}
	for attempt := 1; ; attempt++ {
		err := p.fetchOnce(ctx, item, target, count)
		if err == nil {
			p.progress.done(item.size - counted)
			return nil
		}
		code := model.CodeOf(err)
		if attempt > 1 || ctx.Err() != nil || code != model.CodeNetwork && code != model.CodeIntegrity {
			return err
		}
	}
}

// fetchOnce downloads into a temporary file and renames it once its size and
// SHA-1 are right. A failure leaves nothing behind.
func (p *preparation) fetchOnce(ctx context.Context, item prepareDownload, target string, count func(int64)) error {
	in, err := p.q.Source.Open(ctx, item.url)
	if err != nil {
		return prepareNetworkError(err, "cannot download "+item.url)
	}
	defer func() { _ = in.Close() }()
	body := &prepareBody{r: io.LimitReader(in, item.size+1), ctx: ctx, n: 0, size: item.size, count: count, err: nil}
	return prepareWrite(target, func(out io.Writer) error {
		hash := sha1.New() //nolint:gosec // see the import
		n, err := io.Copy(io.MultiWriter(out, hash), body)
		switch {
		case body.err != nil:
			return prepareNetworkError(body.err, "cannot download "+item.url)
		case err != nil:
			return prepareIOError(err, "cannot write "+item.path)
		case n != item.size || hex.EncodeToString(hash.Sum(nil)) != item.sha1:
			return &model.Error{
				Code: model.CodeIntegrity, Message: item.url + " does not match its published size and SHA-1",
				Hint: "Try again later", Entries: nil, Err: nil,
			}
		}
		return nil
	})
}

// prepareBody counts the bytes of a download and remembers a read error, to tell
// it from a write error.
type prepareBody struct {
	r       io.Reader
	ctx     context.Context
	n, size int64
	count   func(int64)
	err     error
}

func (b *prepareBody) Read(data []byte) (int, error) {
	if err := b.ctx.Err(); err != nil {
		b.err = err
		return 0, err
	}
	n, err := b.r.Read(data)
	b.n += int64(n)
	b.count(min(b.n, b.size))
	if err != nil && !errors.Is(err, io.EOF) {
		b.err = err
	}
	return n, err
}

// prepareWrite replaces target with what fill writes, or leaves it as it was.
func prepareWrite(target string, fill func(io.Writer) error) error {
	out, err := os.CreateTemp(filepath.Dir(target), ".part-*")
	if err != nil {
		return prepareIOError(err, "cannot write to the game folder")
	}
	defer func() { _ = os.Remove(out.Name()) }() // fails once renamed
	err = fill(out)
	if closeErr := out.Close(); err == nil && closeErr != nil {
		err = prepareIOError(closeErr, "cannot write "+target)
	}
	if err != nil {
		return err
	}
	if err := os.Rename(out.Name(), target); err != nil {
		return prepareIOError(err, "cannot write "+target)
	}
	return nil
}

// writeFile replaces the file at a path of the game folder.
func (p *preparation) writeFile(rel string, data []byte) error {
	target, err := p.join(rel)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), prepareDirMode); err != nil {
		return prepareIOError(err, "cannot create a folder for "+rel)
	}
	return prepareWrite(target, func(out io.Writer) error {
		if _, err := out.Write(data); err != nil {
			return prepareIOError(err, "cannot write "+rel)
		}
		return nil
	})
}

// readFile reads a file of the game folder that is at most dataLimit long.
func (p *preparation) readFile(rel string) ([]byte, error) {
	target, err := p.join(rel)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(target) //nolint:gosec // a checked path in the game folder
	if err != nil {
		return nil, prepareIOError(err, "cannot read "+rel)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, prepareDataLimit+1))
	if err != nil {
		return nil, prepareIOError(err, "cannot read "+rel)
	}
	if len(data) > prepareDataLimit {
		return nil, prepareDataError(nil, rel+" is too large")
	}
	return data, nil
}

// hashFile returns the size and SHA-1 of a regular file.
func hashFile(file string) (size int64, sum string, err error) {
	info, err := os.Stat(file)
	if err != nil {
		return 0, "", err
	}
	if !info.Mode().IsRegular() {
		return 0, "", &fs.PathError{Op: "read", Path: file, Err: errors.New("not a regular file")}
	}
	f, err := os.Open(file) //nolint:gosec // a checked path in the game folder
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = f.Close() }()
	hash := sha1.New() //nolint:gosec // see the import
	size, err = io.Copy(hash, f)
	if err != nil {
		return 0, "", err
	}
	return size, hex.EncodeToString(hash.Sum(nil)), nil
}

func hasSize(file string, size int64) bool {
	info, err := os.Stat(file)
	return err == nil && info.Mode().IsRegular() && info.Size() == size
}

func fileMatches(file string, size int64, sum string) bool {
	if !hasSize(file, size) {
		return false
	}
	_, got, err := hashFile(file)
	return err == nil && got == sum
}

// prepareNetworkError keeps the code of an error from a Source.
func prepareNetworkError(err error, message string) error {
	var e *model.Error
	if errors.As(err, &e) || errors.Is(err, context.Canceled) {
		return err
	}
	return &model.Error{Code: model.CodeNetwork, Message: message, Hint: "Check the connection and try again", Entries: nil, Err: err}
}
