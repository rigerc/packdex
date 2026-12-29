package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func TestSyncFailureLeavesPackAlone(t *testing.T) {
	w := standard(t)
	w.write("packdex.toml", []byte(header+"nothing = {}\n"))
	p, err := OpenPack(w.dir)
	if err != nil {
		t.Fatal(err)
	}
	before := p.Lock
	_, err = w.d.Sync(context.Background(), p, nil, false)
	wantCode(t, err, model.CodeNotFound)
	if p.Lock != before || w.read("packdex.lock") != "" {
		t.Fatal("a failed sync changed the pack")
	}
}

func TestSyncWarnsOnBrokenMetadata(t *testing.T) {
	w := standard(t)
	w.project(model.Modrinth, "EEEEEEEE", "broken", model.TypeMod)
	w.release(model.Modrinth, "EEEEEEEE", "1.0", []byte("not a zip"))
	w.write("packdex.toml", []byte(header+"broken = {}\n"))
	p, err := OpenPack(w.dir)
	if err != nil {
		t.Fatal(err)
	}
	warnings, err := w.d.Sync(context.Background(), p, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range warnings {
		if strings.Contains(x.Message, "mod metadata") {
			return
		}
	}
	t.Fatalf("no metadata warning in %v", warnings)
}

func TestSave(t *testing.T) {
	open := func(t *testing.T) (*world, *Pack) {
		t.Helper()
		w := standard(t)
		w.add("jei")
		p := w.pack()
		p.Source = append(p.Source, "# more\n"...)
		e := p.Lock.Entries["jei"]
		e.Name = "renamed"
		p.Lock.Entries["jei"] = e
		return w, p
	}
	t.Run("both written, mode kept", func(t *testing.T) {
		w, p := open(t)
		path := filepath.Join(w.dir, "packdex.toml")
		if err := os.Chmod(path, 0o640); err != nil { // #nosec G302 -- the mode is what is tested
			t.Fatal(err)
		}
		if err := p.Save(); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(w.read("packdex.toml"), "# more") || !strings.Contains(w.read("packdex.lock"), "renamed") {
			t.Fatal("not written")
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0o640 {
			t.Fatalf("mode = %v", info.Mode())
		}
		if err := p.Save(); err != nil {
			t.Fatalf("saving twice: %v", err)
		}
	})
	t.Run("second failure restores the first", func(t *testing.T) {
		w, p := open(t)
		before, calls := w.both(), 0
		err := p.save(func(from, to string) error {
			if calls++; calls == 2 {
				return errors.New("disk full")
			}
			return os.Rename(from, to)
		})
		if err == nil || calls != 2 || w.both() != before {
			t.Fatalf("err = %v, calls = %d, changed = %v", err, calls, w.both() != before)
		}
		entries, err := os.ReadDir(w.dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".packdex.") {
				t.Fatalf("left %s behind", e.Name())
			}
		}
	})
	for _, name := range []string{"packdex.toml", "packdex.lock"} {
		t.Run("changed on disk: "+name, func(t *testing.T) {
			w, p := open(t)
			w.write(name, []byte("edited"))
			before := w.both()
			wantCode(t, p.Save(), model.CodeConflict)
			if w.both() != before {
				t.Fatal("overwrote a concurrent change")
			}
		})
	}
}
