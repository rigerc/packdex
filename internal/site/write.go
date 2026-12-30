package site

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/rigerc/packdex/internal/model"
)

const (
	pageFile = "index.html"
	// generator is in every page. A page without it is not packdex's to replace.
	generator = `<meta name="generator" content="packdex">`
)

// Write puts the page of one pack into dir as index.html, with its font beside
// it, and returns the path of the page. It replaces only a page that packdex
// wrote, and leaves other files alone.
func Write(dir string, p Page) (string, error) {
	page, err := Render(p)
	if err != nil {
		return "", err
	}
	target := filepath.Join(dir, pageFile)
	old, err := os.ReadFile(target) // #nosec G304 -- the output folder chosen by the user
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return "", writeFailed(target, err)
	case !bytes.Contains(old, []byte(generator)):
		return "", &model.Error{
			Code: model.CodeUsage, Message: target + " was not written by packdex",
			Hint: "Choose another folder with --output, or move the file away", Entries: nil, Err: nil,
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil { // #nosec G301 -- a web server must be able to read it
		return "", writeFailed(dir, err)
	}
	for _, name := range []string{"cabin.woff2", "cabin-OFL.txt"} {
		data, err := assets.ReadFile("assets/" + name)
		if err != nil {
			return "", err
		}
		if err := replace(filepath.Join(dir, name), data); err != nil {
			return "", err
		}
	}
	return target, replace(target, page)
}

// replace writes a file so that a reader sees the old or the new one, never a
// part. An unchanged file is not touched.
func replace(target string, data []byte) error {
	if old, err := os.ReadFile(target); err == nil && bytes.Equal(old, data) { // #nosec G304 -- as in Write
		return nil
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".packdex-*")
	if err != nil {
		return writeFailed(target, err)
	}
	_, err = tmp.Write(data)
	// CreateTemp makes it private, but a web server must be able to read it.
	err = errors.Join(err, tmp.Chmod(0o644), tmp.Close())
	if err == nil {
		err = os.Rename(tmp.Name(), target)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return writeFailed(target, err)
	}
	return nil
}

func writeFailed(path string, err error) error {
	return &model.Error{Code: model.CodeInternal, Message: "cannot write " + path, Hint: "", Entries: nil, Err: err}
}
