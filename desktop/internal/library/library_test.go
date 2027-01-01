package library

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := FilePath(dir)
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if f.Version != Version || len(f.Roots) != 0 {
		t.Fatalf("unexpected empty load: %+v", f)
	}
	f.Roots = []string{"/tmp/a", "/tmp/b"}
	if err := Save(path, f); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != Version || len(got.Roots) != 2 || got.Roots[0] != "/tmp/a" {
		t.Fatalf("round trip: %+v", got)
	}
}

func TestDiscover(t *testing.T) {
	root := t.TempDir()
	// A workspace with packs/
	ws := filepath.Join(root, "ws")
	if err := os.MkdirAll(filepath.Join(ws, "packs", "one"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(ws, "packs", "two"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "packs", "one", "packdex.toml"), []byte("format=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "packs", "two", "packdex.toml"), []byte("format=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A single pack root
	single := filepath.Join(root, "single")
	if err := os.MkdirAll(single, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(single, "packdex.toml"), []byte("format=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A plain folder containing packs
	plain := filepath.Join(root, "plain")
	if err := os.MkdirAll(filepath.Join(plain, "p1"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plain, "p1", "packdex.toml"), []byte("format=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	found := Discover([]string{ws, single, plain})
	if len(found) != 4 {
		t.Fatalf("found %d packs: %+v", len(found), found)
	}
	// single pack
	has := map[string]bool{}
	for _, p := range found {
		has[p.Dir] = true
	}
	if !has[single] {
		t.Fatalf("missing single pack: %+v", found)
	}
}

func TestShowTableIsKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.json")
	if err := Save(path, File{Version: Version, Roots: []string{"/packs"}}); err != nil {
		t.Fatal(err)
	}
	if err := NewModel(nil, path).ShowTable(true); err != nil {
		t.Fatal(err)
	}
	f, err := Load(path)
	if err != nil || !f.Table || len(f.Roots) != 1 {
		t.Errorf("saved %+v, %v", f, err)
	}
	if !NewModel(nil, path).Table.Peek() {
		t.Error("the next start shows cards")
	}
}

func TestShowTableLeavesAFileItCannotRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.json")
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := NewModel(nil, path).ShowTable(true); err == nil {
		t.Error("no error")
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "{broken" { // #nosec G304 -- the test made it
		t.Errorf("the file is now %q, %v", b, err)
	}
}
