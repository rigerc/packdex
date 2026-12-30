package app

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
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

// requirementJar is a jar whose metadata declares a required version range
// for the loader.
func requirementJar(t *testing.T, modID, rng string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	out, err := w.Create("META-INF/neoforge.mods.toml")
	if err != nil {
		t.Fatal(err)
	}
	body := "[[mods]]\nmodId = \"" + modID + "\"\n[[dependencies." + modID + "]]\nmodId = \"neoforge\"\ntype = \"required\"\nversionRange = \"" + rng + "\"\n"
	if _, err := out.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSyncChecksRequirements(t *testing.T) {
	// The pack's loader is 21.1.200.
	w := standard(t)
	w.release(model.Modrinth, mrJEI, "1.0", requirementJar(t, "jeix", "[99,)"))

	// A demanding jar is refused and the pack stays as it was.
	w.write("packdex.toml", []byte(header+"jei = {}\n"))
	p, err := OpenPack(w.dir)
	if err != nil {
		t.Fatal(err)
	}
	before := w.both()
	if _, err := w.d.Sync(context.Background(), p, nil, false); model.CodeOf(err) != model.CodeLoaderUnsatisfied {
		t.Fatalf("err = %v", err)
	}
	if w.both() != before {
		t.Fatal("a refused sync changed the pack")
	}

	// With force the range is stored and accepted; nothing re-flags it while
	// the pack stays as it is.
	if _, err = w.d.Sync(context.Background(), p, nil, true); err != nil {
		t.Fatal(err)
	}
	if got := p.Lock.Entries["jei"].Requirements; len(got["neoforge"]) != 1 || got["neoforge"][0].Range != "[99,)" {
		t.Fatalf("requirements = %+v", got)
	}
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	if p, err = OpenPack(w.dir); err != nil {
		t.Fatal(err)
	}
	if _, err := w.d.Sync(context.Background(), p, nil, false); err != nil {
		t.Fatalf("an accepted entry was re-flagged: %v", err)
	}

	// A loader version bump re-checks the stored range without a download.
	w.write("packdex.toml", []byte(strings.Replace(header+"jei = {}\n", "21.1.200", "21.1.201", 1)))
	if p, err = OpenPack(w.dir); err != nil {
		t.Fatal(err)
	}
	if _, err := w.d.Sync(context.Background(), p, nil, false); model.CodeOf(err) != model.CodeLoaderUnsatisfied {
		t.Fatalf("re-check err = %v", err)
	}
	// install and update can accept it again, like add.
	if _, _, err := w.d.Update(context.Background(), w.dir, nil, true, true); err != nil && model.CodeOf(err) != model.CodeUpdatesFound {
		t.Fatalf("update --force: %v", err)
	}
	q := request(w.dir)
	if _, _, err := w.d.Install(context.Background(), q); model.CodeOf(err) != model.CodeLoaderUnsatisfied {
		t.Fatalf("install err = %v", err)
	}
	q.Force = true
	if _, warnings, err := w.d.Install(context.Background(), q); err != nil || !slices.ContainsFunc(warnings, func(w model.Warning) bool { return w.Code == model.CodeLoaderUnsatisfied }) {
		t.Fatalf("install --force = %v, %v", warnings, err)
	}
	q.Force = false
	if _, _, err := w.d.Install(context.Background(), q); err != nil {
		t.Fatalf("install after --force: %v", err)
	}

	// A range the pack satisfies is fine and stored.
	w = standard(t)
	w.release(model.Modrinth, mrJEI, "1.0", requirementJar(t, "jeix", "[21.1,)"))
	w.write("packdex.toml", []byte(header+"jei = {}\n"))
	p, err = OpenPack(w.dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.d.Sync(context.Background(), p, nil, false); err != nil {
		t.Fatal(err)
	}
	if got := p.Lock.Entries["jei"].Requirements; len(got["neoforge"]) != 1 || got["neoforge"][0].Range != "[21.1,)" {
		t.Fatalf("requirements = %+v", got)
	}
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

func TestMismatchedLockIsRepaired(t *testing.T) {
	// A lock from before the loader line was checked keeps its entries once
	// packdex.toml names a version of the right line.
	w := standard(t)
	w.add("jei")
	w.write("packdex.lock", []byte(strings.Replace(w.read("packdex.lock"), "21.1.200", "20.6.88", 1)))
	p, err := OpenPack(w.dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.CheckLock(); model.CodeOf(err) != model.CodeLockStale {
		t.Fatalf("CheckLock = %v", err)
	}
	w.install(request(w.dir))
	if p = w.pack(); p.Lock.Loader.Version != "21.1.200" || p.Lock.Entries["jei"].Version == "" {
		t.Fatalf("lock = %+v", p.Lock)
	}
}
