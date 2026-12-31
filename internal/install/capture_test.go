package install

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func TestCapture(t *testing.T) {
	dir := t.TempDir()
	p := pack{
		mods:  map[string]string{"alpha": "jar"},
		files: map[string]string{"common/config/a": "a", "common/config/b": "b", "server/config/s": "s", "common/keep": "k"},
	}
	opts, _ := options(t, dir, p)
	if _, err := Install(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	state, _, err := ReadState(dir)
	if err != nil {
		t.Fatal(err)
	}
	// The pack moves on for one file the user did not touch.
	put(t, opts.PackDir, map[string]string{"files/common/keep": "newer"})
	put(t, dir, map[string]string{
		"config/a": "a2", "config/s": "s2", "config/n": "n", "config/b.new": "x", "mods/extra.jar": "x",
		"world/level.dat": "x", "world/serverconfig/w.toml": "w", "logs/latest.log": "x", "crash-reports/c.txt": "x",
		"cache/x": "x", "debug.log": "x",
	})
	capture := func(paths ...string) (CaptureResult, error) {
		return Capture(CaptureOptions{GameDir: dir, PackDir: opts.PackDir, State: state, Paths: paths, Options: nil})
	}
	list, err := capture()
	if err != nil {
		t.Fatal(err)
	}
	want := []Captured{
		{Path: "config/a", Status: CaptureChanged, Dest: "files/common/config/a"},
		{Path: "config/n", Status: CaptureNew, Dest: "files/common/config/n"},
		{Path: "config/s", Status: CaptureChanged, Dest: "files/server/config/s"},
	}
	if list.Copied || len(list.Files) != len(want) {
		t.Fatalf("list = %+v", list)
	}
	for i := range want {
		if list.Files[i] != want[i] {
			t.Fatalf("file %d = %+v", i, list.Files[i])
		}
	}
	if _, err := capture("config", "world/serverconfig/w.toml"); err != nil {
		t.Fatal(err)
	}
	wantFiles := map[string]string{
		"common/config/a": "a2", "common/config/b": "b", "common/config/n": "n", "server/config/s": "s2",
		"common/keep": "newer", "common/world/serverconfig/w.toml": "w",
	}
	if got := tree(t, filepath.Join(opts.PackDir, "files")); !maps.Equal(got, wantFiles) {
		t.Fatalf("files = %v", got)
	}

	for path, code := range map[string]model.Code{
		"../x": model.CodeUnsafePath, ".packdex/state.json": model.CodeUnsafePath,
		"mods/extra.jar": model.CodeUsage, "nothing": model.CodeNotFound,
	} {
		_, err := capture(path)
		wantCode(t, err, code)
	}

	// A link in files/ must not send the copy elsewhere.
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(opts.PackDir, "files", "common", "linked")); err != nil {
		t.Skip("no symlinks here")
	}
	put(t, dir, map[string]string{"linked/f": "f"})
	_, err = capture("linked")
	wantCode(t, err, model.CodeUnsafePath)
	if got := tree(t, outside); len(got) > 1 {
		t.Fatalf("wrote outside: %v", got)
	}
}
