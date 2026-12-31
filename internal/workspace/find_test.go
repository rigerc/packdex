package workspace

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func makePack(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "packdex.toml"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

func makeDir(t *testing.T, path ...string) string {
	t.Helper()
	dir := filepath.Join(path...)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestPacksAreTheDirectChildrenWithAManifest(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	makePack(t, filepath.Join(root, "packs", "b"))
	makePack(t, filepath.Join(root, "packs", "a"))
	makePack(t, filepath.Join(root, "packs", "group", "deep"))
	makeDir(t, root, "packs", "empty")
	makeDir(t, root, "packs", "odd", "packdex.toml") // a folder, not a file
	if err := os.WriteFile(filepath.Join(root, "packs", "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := Packs(root); !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("got %q", got)
	}
}

func TestPacksLeavesOutLinks(t *testing.T) {
	t.Parallel()
	root, outside := t.TempDir(), t.TempDir()
	makePack(t, filepath.Join(outside, "x"))
	makeDir(t, root, "packs", "c")
	if err := os.Symlink(filepath.Join(outside, "x"), filepath.Join(root, "packs", "linked")); err != nil {
		t.Skip("no symlinks here")
	}
	if err := os.Symlink(filepath.Join(outside, "x", "packdex.toml"), filepath.Join(root, "packs", "c", "packdex.toml")); err != nil {
		t.Fatal(err)
	}
	if got := Packs(root); len(got) != 0 {
		t.Fatalf("links were followed: %q", got)
	}
	other := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(other, "packs")); err != nil {
		t.Fatal(err)
	}
	if got := Packs(other); len(got) != 0 {
		t.Fatalf("a linked packs folder was used: %q", got)
	}
}

func TestFindStopsAtTheRepository(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	makePack(t, filepath.Join(home, "packs", "mine"))
	below := makeDir(t, home, "work", "scripts")

	if root, names := Find(home); root != home || !slices.Equal(names, []string{"mine"}) {
		t.Fatalf("in the folder itself: %q %q", root, names)
	}
	if root, names := Find(below); root != "" || len(names) != 0 {
		t.Fatalf("without Git, a folder above was used: %q %q", root, names)
	}
	// The repository ends the search.
	makeDir(t, home, "work", ".git")
	if root, _ := Find(below); root != "" {
		t.Fatalf("left the repository: %q", root)
	}
	if err := os.Remove(filepath.Join(home, "work", ".git")); err != nil {
		t.Fatal(err)
	}
	// A worktree has a file instead of a folder.
	if err := os.WriteFile(filepath.Join(home, ".git"), []byte("gitdir: x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if root, _ := Find(below); root != home {
		t.Fatalf("not found from below: %q", root)
	}
}
