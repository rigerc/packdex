package install

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
)

func lockEntry(filename string, side model.Side) lock.Entry {
	var ref model.FileRef
	ref.Source, ref.Filename, ref.Size, ref.Hashes.SHA512 = model.URL, filename, 1, sum(filename)
	var e lock.Entry
	e.Type, e.Source, e.Side = model.TypeMod, model.URL, side
	e.Files = map[model.Source]model.FileRef{model.URL: ref}
	return e
}

func testPack(entries map[string]lock.Entry) (*lock.Lock, *manifest.Manifest) {
	l := &lock.Lock{Minecraft: "1.21.1", Loader: model.Loader{Name: "neoforge", Version: "1"}, Entries: entries}
	var m manifest.Manifest
	m.Name, m.Version = "Test", "1"
	return l, &m
}

func TestPackFiles(t *testing.T) {
	dir := t.TempDir()
	if got, err := PackFiles(dir); err != nil || len(got) != 0 {
		t.Fatalf("no files/: %v, %v", got, err)
	}
	put(t, dir, map[string]string{
		"files/common/config/a": "x", "files/client/config/B": "x", "files/server/config/b": "x",
		"files/server/ops": "x", "files/common/.gitkeep": "",
	})
	put(t, dir, map[string]string{
		"files/common/config/c": "common", "files/server/config/c": "server",
	})
	got, err := PackFiles(dir)
	want := []SidedFile{
		{Path: "config/B", Side: model.SideBoth, Local: filepath.Join(dir, "files", "client", "config", "B")},
		{Path: "config/a", Side: model.SideBoth, Local: filepath.Join(dir, "files", "common", "config", "a")},
		{Path: "config/c", Side: model.SideClient, Local: filepath.Join(dir, "files", "common", "config", "c")},
		{Path: "config/c", Side: model.SideServer, Local: filepath.Join(dir, "files", "server", "config", "c")},
		{Path: "ops", Side: model.SideServer, Local: filepath.Join(dir, "files", "server", "ops")},
	}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("files = %v, %v", got, err)
	}
	if err := os.Symlink("ops", filepath.Join(dir, "files", "server", "link")); err != nil {
		t.Skip("no symlinks here")
	}
	if _, err := PackFiles(dir); model.CodeOf(err) != model.CodeUnsafePath {
		t.Fatalf("link: %v", err)
	}
}

func TestBuildWanted(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, map[string]string{
		"files/common/config/a": "common", "files/server/config/A": "server", "files/client/only": "c",
		"files/common/.DS_Store": "x", "files/common/Thumbs.db": "x", "files/common/empty/.gitkeep": "",
	})
	l, m := testPack(map[string]lock.Entry{
		"both":   lockEntry("both.jar", model.SideBoth),
		"client": lockEntry("client.jar", model.SideClient),
		"forced": lockEntry("forced.jar", model.SideClient),
		"off":    lockEntry("off.jar", model.SideBoth),
	})
	no := false
	var forced, off manifest.Entry
	forced.Side = model.SideServer
	off.Optional, off.Default = true, &no
	m.Mods = map[string]manifest.Entry{"forced": forced, "off": off}
	w, err := BuildWanted(dir, l, m, model.SideServer)
	if err != nil {
		t.Fatal(err)
	}
	got := slices.Sorted(maps.Keys(w.Files))
	if !slices.Equal(got, []string{"config/A", "mods/both.jar", "mods/forced.jar"}) {
		t.Fatalf("files = %v", got)
	}
	if w.Files["config/A"].From.File != "files/server/config/A" {
		t.Fatalf("from = %+v", w.Files["config/A"].From)
	}
}

func TestBuildWantedServerModsOnClient(t *testing.T) {
	l, m := testPack(map[string]lock.Entry{
		"client": lockEntry("client.jar", model.SideClient),
		"kept":   lockEntry("kept.jar", model.SideServer),
		"world":  lockEntry("world.jar", model.SideServer),
	})
	m.Mods = map[string]manifest.Entry{"kept": {Side: model.SideServer}}
	for _, tc := range []struct {
		on   bool
		side model.Side
		want []string
	}{
		{false, model.SideClient, []string{"mods/client.jar"}},
		{true, model.SideClient, []string{"mods/client.jar", "mods/world.jar"}},
		{true, model.SideServer, []string{"mods/kept.jar", "mods/world.jar"}},
	} {
		m.ServerModsOnClient = tc.on
		w, err := BuildWanted(t.TempDir(), l, m, tc.side)
		if err != nil {
			t.Fatal(err)
		}
		if got := slices.Sorted(maps.Keys(w.Files)); !slices.Equal(got, tc.want) {
			t.Errorf("on=%v %s: files = %v", tc.on, tc.side, got)
		}
	}
}

func TestBuildWantedErrors(t *testing.T) {
	tests := map[string]struct {
		files map[string]string
		code  model.Code
	}{
		"same path as an entry": {map[string]string{"files/common/Mods/A.jar": "x"}, model.CodeConflict},
		"file and folder":       {map[string]string{"files/common/mods": "x"}, model.CodeConflict},
		"own folder":            {map[string]string{"files/common/.packdex/state.json": "x"}, model.CodeUnsafePath},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			put(t, dir, tc.files)
			l, m := testPack(map[string]lock.Entry{"a": lockEntry("a.jar", model.SideBoth)})
			_, err := BuildWanted(dir, l, m, model.SideServer)
			wantCode(t, err, tc.code)
		})
	}
	t.Run("symlink", func(t *testing.T) {
		for _, link := range []string{"files", "files/common", "files/common/link"} {
			dir := t.TempDir()
			full := filepath.Join(dir, filepath.FromSlash(link))
			if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(t.TempDir(), full); err != nil {
				t.Skip("no symlinks here")
			}
			l, m := testPack(nil)
			_, err := BuildWanted(dir, l, m, model.SideServer)
			wantCode(t, err, model.CodeUnsafePath)
		}
	})
}
