package cli_test

import (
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
	want := filepath.Join(p.dir, "dist", "site", "index.html")
	code, stdout, stderr := p.run("site")
	if code != 0 || !strings.Contains(stdout, "Wrote "+want) {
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
	if code, _, _ := p.run("site", "nowhere"); code != 3 {
		t.Errorf("no pack: exit %d", code)
	}
	if code, _, _ := p.run("site", "a", "b"); code != 2 {
		t.Errorf("two packs: exit %d", code)
	}
}
