package app

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/install"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/model"
)

func writeManifest(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "packdex.toml"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeLock(t *testing.T, dir string, l *lock.Lock) {
	t.Helper()
	data, err := lock.Encode(l)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "packdex.lock"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestOverview(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeManifest(t, dir, header+`
[mods.sodium]
modrinth = "AANobbMI"

[mods.lithium]
modrinth = "gvQqBUqZ"

[resourcepacks.faithful]
modrinth = "r4GILswZ"

[shaders.complementary]
modrinth = "HVnmMxH1"
`)
	p, err := OpenPack(dir)
	if err != nil {
		t.Fatal(err)
	}
	mk := func(typ model.Type, key, name string) lock.Entry {
		var f model.FileRef
		f.Source = model.Modrinth
		f.ProjectID = "AAAAAAAA"
		f.FileID = "VVVVVVVV"
		f.Filename = name + ".jar"
		f.Size = 1
		f.Hashes = model.Hashes{SHA1: strings.Repeat("a", 40), SHA512: strings.Repeat("b", 128)}
		f.URL = "https://cdn.modrinth.com/data/" + f.ProjectID + "/versions/" + f.FileID + "/" + f.Filename
		req := p.Manifest.Table(typ)[key].Request
		return lock.Entry{
			Type: typ, Name: name, Version: "1.0.0", Side: model.SideBoth,
			Source: model.Modrinth, Request: &req, Dependencies: []string{},
			Pairing: model.PairNone, Files: map[model.Source]model.FileRef{model.Modrinth: f},
		}
	}
	writeLock(t, dir, &lock.Lock{
		Minecraft: p.Manifest.Minecraft,
		Loader:    p.Manifest.Loader,
		Entries: map[string]lock.Entry{
			"sodium":        mk(model.TypeMod, "sodium", "Sodium"),
			"lithium":       mk(model.TypeMod, "lithium", "Lithium"),
			"faithful":      mk(model.TypeResourcePack, "faithful", "Faithful"),
			"complementary": mk(model.TypeShader, "complementary", "Complementary"),
		},
	})

	got, err := (&Deps{}).Overview(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := OverviewResult{
		Dir:           dir,
		Name:          "Test",
		Version:       "0.1.0",
		Summary:       "",
		Minecraft:     "1.21.1",
		Loader:        model.Loader{Name: "neoforge", Version: "21.1.200"},
		Mods:          2,
		ResourcePacks: 1,
		Shaders:       1,
		HasLock:       true,
		Stale:         false,
		StaleEntries:  nil,
		Launcher:      nil,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("overview = %#v, want %#v", got, want)
	}
}

func TestOverviewStaleAndMissingLock(t *testing.T) {
	t.Parallel()
	const manifestWithMod = header + `
[mods.sodium]
modrinth = "AANobbMI"
`

	t.Run("missing lock", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeManifest(t, dir, manifestWithMod)

		got, err := (&Deps{}).Overview(dir)
		if err != nil {
			t.Fatal(err)
		}
		if got.HasLock {
			t.Fatal("has_lock = true, want false")
		}
		if !got.Stale {
			t.Fatal("stale = false, want true")
		}
		if !slices.Equal(got.StaleEntries, []string{"sodium"}) {
			t.Fatalf("stale_entries = %v, want [sodium]", got.StaleEntries)
		}
	})

	t.Run("stale lock", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeManifest(t, dir, manifestWithMod)
		writeLock(t, dir, &lock.Lock{
			Minecraft: "1.21.1",
			Loader:    model.Loader{Name: "neoforge", Version: "21.1.200"},
			Entries:   map[string]lock.Entry{},
		})

		got, err := (&Deps{}).Overview(dir)
		if err != nil {
			t.Fatal(err)
		}
		if !got.HasLock {
			t.Fatal("has_lock = false, want true")
		}
		if !got.Stale {
			t.Fatal("stale = false, want true")
		}
		if !slices.Equal(got.StaleEntries, []string{"sodium"}) {
			t.Fatalf("stale_entries = %v, want [sodium]", got.StaleEntries)
		}
	})
}

func TestOverviewLauncher(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeManifest(t, dir, header)
	writeLock(t, dir, &lock.Lock{
		Minecraft: "1.21.1",
		Loader:    model.Loader{Name: "neoforge", Version: "21.1.200"},
		Entries:   map[string]lock.Entry{},
	})
	if err := install.WriteLocal(dir, install.Local{
		Launcher: &install.Launcher{Name: "prism", Instance: "MyPack", Managed: true},
	}); err != nil {
		t.Fatal(err)
	}

	got, err := (&Deps{}).Overview(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := &OverviewLauncher{Name: "prism", Instance: "MyPack", Managed: true}
	if !reflect.DeepEqual(got.Launcher, want) {
		t.Fatalf("launcher = %#v, want %#v", got.Launcher, want)
	}
}

func TestOverviewMissingPack(t *testing.T) {
	t.Parallel()
	_, err := (&Deps{}).Overview(t.TempDir())
	wantCode(t, err, model.CodePackNotFound)
}
