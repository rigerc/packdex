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
	// upLink is in every page that belongs to a front page. Other pages in a
	// folder of the site were written on their own and are not replaced by it.
	upLink = `<link rel="up" href="../index.html">`
)

func fontFiles() []string { return []string{"cabin.woff2", "cabin-OFL.txt"} }

// Site is where the pages were written.
type Site struct {
	Front string   // "" for one pack
	Pages []string // in the order of the packs
}

// Write puts the site of the packs into dir: the page of one pack, or a front page
// and a folder with a page for each of several. It replaces a site that packdex
// wrote there before, also the pages of packs that are gone, and leaves other
// files alone. Nothing is written if any page cannot be.
func Write(dir string, pages []Page) (Site, error) {
	out := Site{Front: "", Pages: nil}
	contents := map[string][]byte{}
	front := filepath.Join(dir, pageFile)
	for _, p := range pages {
		target := front
		if len(pages) > 1 {
			target = filepath.Join(dir, p.Slug, pageFile)
		}
		data, err := Render(p, len(pages) > 1)
		if err != nil {
			return out, err
		}
		contents[target] = data
		out.Pages = append(out.Pages, target)
	}
	order := out.Pages
	if len(pages) > 1 {
		data, err := RenderFront(pages)
		if err != nil {
			return out, err
		}
		contents[front] = data
		out.Front = front
		// The front page comes last, so that its links always lead somewhere.
		order = append(order[:len(order):len(order)], front)
	}
	for _, target := range order {
		// A link could lead out of the site.
		if info, err := os.Lstat(filepath.Dir(target)); target != front && err == nil && !info.IsDir() {
			return out, &model.Error{Code: model.CodeUnsafePath, Message: filepath.Dir(target) + " is not a folder", Hint: "Move it away", Entries: nil, Err: nil}
		}
		if err := checkOurs(target); err != nil {
			return out, err
		}
	}
	for _, target := range order {
		if err := writePage(target, contents[target]); err != nil {
			return out, err
		}
	}
	return out, removeStale(dir, contents)
}

// checkOurs refuses a page that packdex did not write.
func checkOurs(target string) error {
	old, err := os.ReadFile(target) // #nosec G304 -- the output folder chosen by the user
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return writeFailed(target, err)
	case !bytes.Contains(old, []byte(generator)):
		return &model.Error{
			Code: model.CodeUsage, Message: target + " was not written by packdex",
			Hint: "Choose another folder with --output, or move the file away", Entries: nil, Err: nil,
		}
	}
	return nil
}

func writePage(target string, page []byte) error {
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil { // #nosec G301 -- a web server must be able to read it
		return writeFailed(dir, err)
	}
	for _, name := range fontFiles() {
		data, err := assets.ReadFile("assets/" + name)
		if err != nil {
			return err
		}
		if err := replace(filepath.Join(dir, name), data); err != nil {
			return err
		}
	}
	return replace(target, page)
}

// removeStale removes the pages of an earlier front page that are not in keep.
func removeStale(dir string, keep map[string][]byte) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return writeFailed(dir, err)
	}
	for _, e := range entries {
		folder := filepath.Join(dir, e.Name())
		target := filepath.Join(folder, pageFile)
		if _, ok := keep[target]; ok || !e.IsDir() {
			continue
		}
		page, err := os.ReadFile(target) // #nosec G304 -- as in checkOurs
		if err != nil || !bytes.Contains(page, []byte(generator)) || !bytes.Contains(page, []byte(upLink)) {
			continue
		}
		for _, name := range append(fontFiles(), pageFile) {
			if err := os.Remove(filepath.Join(folder, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return writeFailed(folder, err)
			}
		}
		_ = os.Remove(folder) // stays when it has other files
	}
	return nil
}

// replace writes a file so that a reader sees the old or the new one, never a
// part. An unchanged file is not touched.
func replace(target string, data []byte) error {
	if old, err := os.ReadFile(target); err == nil && bytes.Equal(old, data) { // #nosec G304 -- as in checkOurs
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
