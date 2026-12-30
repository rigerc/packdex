package site

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func tree(t *testing.T, dir string) string {
	t.Helper()
	var out []string
	err := fs.WalkDir(os.DirFS(dir), ".", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && !strings.HasPrefix(d.Name(), "cabin") {
			out = append(out, path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(out, " ")
}

func put(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, dir string, pages ...Page) Site {
	t.Helper()
	got, err := Write(dir, pages)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path) // #nosec G304 -- a file of the test
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestWriteOnePage(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "site")
	got := write(t, dir, pageWith(mod("One")))
	if got.Front != "" || len(got.Pages) != 1 || got.Pages[0] != filepath.Join(dir, "index.html") {
		t.Fatalf("site = %+v", got)
	}
	put(t, filepath.Join(dir, "CNAME"), "x")
	write(t, dir, pageWith(mod("Two")))
	if got := tree(t, dir); got != "CNAME index.html" {
		t.Fatalf("files = %s", got)
	}
	if page := read(t, got.Pages[0]); !strings.Contains(page, "Two") || strings.Contains(page, upLink) || strings.Contains(page, `class="home"`) {
		t.Fatal("not replaced, or linked to a front page")
	}
	for _, name := range fontFiles() {
		read(t, filepath.Join(dir, name))
	}
}

func TestWriteSeveralPages(t *testing.T) {
	dir := t.TempDir()
	// A page that was written on its own does not belong to this site.
	write(t, filepath.Join(dir, "alone"), pageWith())
	got := write(t, dir, packOf("one"), packOf("two"), packOf("three"))
	if got.Front != filepath.Join(dir, "index.html") || got.Pages[1] != filepath.Join(dir, "two", "index.html") {
		t.Fatalf("site = %+v", got)
	}
	contains(t, read(t, got.Pages[1]), upLink, `<a href="../index.html#line=two" target="_self">Compare</a>`)
	put(t, filepath.Join(dir, "two", "notes.txt"), "mine")
	put(t, filepath.Join(dir, "other", "index.html"), "mine")
	write(t, dir, packOf("one"), packOf("four"))
	if got := tree(t, dir); got != "alone/index.html four/index.html index.html one/index.html other/index.html two/notes.txt" {
		t.Fatalf("files = %s", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "three")); err == nil {
		t.Fatal("an empty folder stayed")
	}
	write(t, dir, pageWith())
	if got := tree(t, dir); got != "alone/index.html index.html other/index.html two/notes.txt" {
		t.Fatalf("files = %s", got)
	}
}

func TestWriteRefusals(t *testing.T) {
	dir := t.TempDir()
	mine := filepath.Join(dir, "two", "index.html")
	put(t, mine, "my own page")
	if _, err := Write(dir, []Page{packOf("one"), packOf("two")}); model.CodeOf(err) != model.CodeUsage {
		t.Fatalf("foreign page: %v", err)
	}
	if got := tree(t, dir); got != "two/index.html" || read(t, mine) != "my own page" {
		t.Fatalf("files = %s", got)
	}
	if _, err := Write(mine, []Page{pageWith()}); model.CodeOf(err) != model.CodeInternal {
		t.Fatalf("a file as folder: %v", err)
	}
	blocked := t.TempDir()
	put(t, filepath.Join(blocked, "cabin.woff2", "x"), "")
	if _, err := Write(blocked, []Page{pageWith()}); model.CodeOf(err) != model.CodeInternal {
		t.Fatalf("a folder in the way: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(blocked, ".packdex-*")); left != nil {
		t.Fatalf("left %v", left)
	}
	linked, elsewhere := t.TempDir(), t.TempDir()
	if err := os.Symlink(elsewhere, filepath.Join(linked, "one")); err != nil {
		t.Skip("no symlinks here")
	}
	if _, err := Write(linked, []Page{packOf("one"), packOf("two")}); model.CodeOf(err) != model.CodeUnsafePath || tree(t, elsewhere) != "" {
		t.Fatalf("a link in the site: %v", err)
	}
}
