package install

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rigerc/packdex/internal/fetch"
	"github.com/rigerc/packdex/internal/model"
)

func sum(content string) string {
	h := sha512.Sum512([]byte(content))
	return hex.EncodeToString(h[:])
}

// put writes files below root, keyed by slash paths.
func put(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// tree reads every file below root except the lock file; empty folders are
// listed with a trailing slash.
func tree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(full string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, full)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			entries, err := os.ReadDir(full)
			if err == nil && len(entries) == 0 {
				out[rel+"/"] = ""
			}
			return err
		}
		if rel == ".packdex/lock" {
			return nil
		}
		data, err := os.ReadFile(full) //nolint:gosec // test folder
		out[rel] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// game is tree without packdex's own files.
func game(t *testing.T, root string) map[string]string {
	t.Helper()
	out := tree(t, root)
	maps.DeleteFunc(out, func(k, _ string) bool { return strings.HasPrefix(k, ".packdex/") })
	return out
}

// pack is a test pack: downloaded entries and files/ contents.
type pack struct {
	mods  map[string]string // key to jar content; the jar is mods/<key>.jar
	files map[string]string // below files/
}

type fakeFetcher struct {
	cache  string
	blobs  map[string]string // filename to content
	err    error
	during func()
}

func (f *fakeFetcher) FetchAll(_ context.Context, refs map[string]model.FileRef) (map[string]fetch.Result, error) {
	if f.err != nil {
		return nil, f.err
	}
	if f.during != nil {
		f.during()
	}
	out := map[string]fetch.Result{}
	for _, key := range slices.Sorted(maps.Keys(refs)) {
		content, ok := f.blobs[refs[key].Filename]
		if !ok {
			return nil, errors.New("unknown file " + refs[key].Filename)
		}
		path := filepath.Join(f.cache, sum(content))
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			return nil, err
		}
		out[key] = fetch.Result{Path: path, Hashes: refs[key].Hashes, Size: int64(len(content))}
	}
	return out, nil
}

func options(t *testing.T, gameDir string, p pack) (Options, *fakeFetcher) {
	t.Helper()
	packDir := t.TempDir()
	put(t, filepath.Join(packDir, "files"), p.files)
	files, err := packFiles(packDir, model.SideServer)
	if err != nil {
		t.Fatal(err)
	}
	fetcher := &fakeFetcher{cache: t.TempDir(), blobs: map[string]string{}, err: nil, during: nil}
	want := Wanted{
		Side: model.SideServer, Name: "Test", Version: "1", Minecraft: "1.21.1",
		Loader: model.Loader{Name: model.LoaderNeoForge, Version: "21.1.1"}, Files: map[string]WantedFile{}, Overwrite: false,
	}
	for key, content := range p.mods {
		name := key + ".jar"
		fetcher.blobs[name] = content
		var ref model.FileRef
		ref.Source, ref.Filename, ref.Size = model.URL, name, int64(len(content))
		want.Files["mods/"+name] = WantedFile{
			SHA512: sum(content), Size: int64(len(content)), From: From{Entry: key, File: ""},
			Ref: ref, Local: "", Exec: false,
		}
	}
	for _, f := range files {
		content := p.files[strings.TrimPrefix(f.from, "files/")]
		want.Files[f.path] = WantedFile{
			SHA512: sum(content), Size: int64(len(content)), From: From{Entry: "", File: f.from},
			Ref: model.FileRef{}, Local: f.local, Exec: false,
		}
	}
	return Options{
		GameDir: gameDir, Wanted: want, Origin: Origin{Type: OriginFolder, URL: "", Ref: "", Commit: "", Path: "/pack"},
		PackDir: packDir, Fetcher: fetcher, Lock: nil, DryRun: false,
		Now: func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) }, hook: nil,
	}, fetcher
}

func mustInstall(t *testing.T, gameDir string, p pack) Result {
	t.Helper()
	opts, _ := options(t, gameDir, p)
	res, err := Install(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func wantCode(t *testing.T, err error, code model.Code) {
	t.Helper()
	if err == nil || model.CodeOf(err) != code {
		t.Fatalf("error = %v, want code %s", err, code)
	}
}

// errorText is the message and hint a user sees.
func errorText(err error) string {
	var me *model.Error
	if !errors.As(err, &me) {
		return ""
	}
	return me.Error() + "\n" + me.Hint
}

func removeIn(t *testing.T, root, rel string) {
	t.Helper()
	if err := os.Remove(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
		t.Fatal(err)
	}
}
