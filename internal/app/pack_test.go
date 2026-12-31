package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

// workspaceOf makes a folder with the named packs in packs/.
func workspaceOf(t *testing.T, names ...string) string {
	t.Helper()
	root := t.TempDir()
	for _, name := range names {
		dir := filepath.Join(root, "packs", name)
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "packdex.toml"), []byte(header), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestFindPackInAWorkspace(t *testing.T) {
	t.Parallel()
	one := workspaceOf(t, "a")
	var used []string
	d := &Deps{FoundPack: func(name string) { used = append(used, name) }}
	for range 2 {
		if got, err := d.findPack(one); err != nil || got != filepath.Join(one, "packs", "a") {
			t.Fatalf("%q %v", got, err)
		}
	}
	if !slices.Equal(used, []string{"a"}) {
		t.Fatalf("told %q, want a once", used)
	}

	two := workspaceOf(t, "a", "b")
	_, err := (&Deps{}).findPack(two)
	wantCode(t, err, model.CodePackAmbiguous)
	// Commands that need no pack go on without one, and do not ask.
	asked := 0
	d = &Deps{ChoosePack: func([]string) (int, error) { asked++; return 1, nil }}
	_, err = d.findIfClear(two)
	wantCode(t, err, model.CodePackNotFound)
	if asked != 0 {
		t.Fatal("asked although no pack is needed")
	}
	for range 2 {
		if got, err := d.findPack(two); err != nil || got != filepath.Join(two, "packs", "b") {
			t.Fatalf("%q %v", got, err)
		}
	}
	if got, err := d.findIfClear(two); err != nil || asked != 1 || filepath.Base(got) != "b" {
		t.Fatalf("%q %v, asked %d times", got, err, asked)
	}

	cancel := &model.Error{Code: model.CodeCancelled, Message: "cancelled", Hint: "", Entries: nil, Err: nil}
	_, err = (&Deps{ChoosePack: func([]string) (int, error) { return 0, cancel }}).findPack(two)
	wantCode(t, err, model.CodeCancelled)
}

func TestSelectPack(t *testing.T) {
	t.Parallel()
	root := workspaceOf(t, "a", "b")
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o750); err != nil {
		t.Fatal(err)
	}
	inA := filepath.Join(root, "packs", "a")
	for _, name := range []string{"b", "packs/b", "packs/b/"} {
		d := &Deps{}
		if err := d.SelectPack(inA, name); err != nil {
			t.Fatal(err)
		}
		// It wins over the pack around the working folder.
		if got, err := d.findPack(inA); err != nil || got != filepath.Join(root, "packs", "b") {
			t.Fatalf("%s: %q %v", name, got, err)
		}
	}
	for name, code := range map[string]model.Code{
		"": model.CodeUsage, "c": model.CodePackNotFound, "../b": model.CodePackNotFound, "packs": model.CodePackNotFound,
	} {
		wantCode(t, (&Deps{}).SelectPack(root, name), code)
	}
	wantCode(t, (&Deps{}).SelectPack(t.TempDir(), "a"), model.CodePackNotFound)
}
