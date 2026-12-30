package cli_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSiteCommand(t *testing.T) {
	p := newEditPack(t)
	if code, _, stderr := p.run("add", "./mine.jar"); code != 0 {
		t.Fatal(stderr)
	}
	folder := filepath.Join(p.dir, "website")
	want := filepath.Join(folder, "index.html")
	code, stdout, stderr := p.run("site")
	if code != 0 || !strings.Contains(stdout, "Your page is ready: "+folder+"\n") || !strings.Contains(stdout, "add --open") {
		t.Fatalf("%d %q %q", code, stdout, stderr)
	}
	if data, err := os.ReadFile(want); err != nil || !strings.Contains(string(data), "Mine &amp; Yours") { // #nosec G304 -- a file of the test
		t.Fatalf("page: %v", err)
	}
	code, stdout, _ = p.run("site", p.dir, "--output", "web", "--json")
	got := one(t, stdout)
	pages, ok := got.Data["pages"].([]any)
	if code != 0 || !got.OK || got.Data["output"] != filepath.Join(p.dir, "web") || !ok || len(pages) != 1 {
		t.Fatalf("%d %s", code, stdout)
	}
	if code, stdout, _ := p.run("site", "nowhere"); code != 3 || stdout != "" {
		t.Errorf("no pack: exit %d, %q", code, stdout)
	}

	// Without a browser the page is still written.
	if code, _, stderr := p.run("site", "--open"); code != 0 || !strings.Contains(stderr, "cannot open the page") {
		t.Errorf("no browser: exit %d, %q", code, stderr)
	}
	var opened string
	p.env.Open = func(path string) error { opened = path; return nil }
	if code, stdout, _ := p.run("site", "--open"); code != 0 || opened != want || !strings.Contains(stdout, "Opening it") {
		t.Errorf("--open: exit %d, opened %q, %q", code, opened, stdout)
	}
	p.env.Open = func(string) error { return errors.New("no program") }
	if code, _, stderr := p.run("site", "--open"); code != 0 || !strings.Contains(stderr, "no program") {
		t.Errorf("a browser that fails: exit %d, %q", code, stderr)
	}
}

func TestSiteCommandWithSeveralPacks(t *testing.T) {
	p, other := newEditPack(t), newEditPack(t)
	path := filepath.Join(other.dir, "packdex.toml")
	data, err := os.ReadFile(path) // #nosec G304 -- a file of the test
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(data), `name = "T"`, `name = "Other"`, 1)), 0o600); err != nil { // #nosec G703 -- as above
		t.Fatal(err)
	}
	if code, _, stderr := p.run("site", ".", other.dir); code != 2 || !strings.Contains(stderr, "--output") {
		t.Fatalf("no folder: exit %d, %q", code, stderr)
	}
	p.env.Interactive, p.env.StdinTerminal = true, true
	if code, _, stderr := p.run("site", ".", other.dir, "--yes"); code != 2 {
		t.Fatalf("--yes: exit %d, %q", code, stderr)
	}
	opened := ""
	p.env.Open = func(path string) error { opened = path; return nil }
	for answer, folder := range map[string]string{"ours\n": "ours", "": "website"} {
		p.env.Stdin = strings.NewReader(answer)
		code, stdout, stderr := p.run("site", ".", other.dir, "--open")
		folder = filepath.Join(p.dir, folder)
		if code != 0 || !strings.Contains(stderr, "Folder for the site") || !strings.Contains(stdout, "Your site with 2 packs is ready: "+folder) ||
			opened != filepath.Join(folder, "index.html") {
			t.Fatalf("answer %q: exit %d, opened %q, %q, %q", answer, code, opened, stdout, stderr)
		}
	}
}
