package install

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
)

var (
	v1 = pack{
		mods: map[string]string{"alpha": "alpha-1", "old": "old-1", "edited": "edited-1"},
		files: map[string]string{
			"common/config/a.toml": "a=1", "common/config/b.toml": "b=1", "common/config/same.toml": "s",
			"common/gone/deep/x.txt": "x", "common/server.properties": "common", "server/server.properties": "server",
			"common/swap": "a file that becomes a folder", "common/dir/inner": "a folder that becomes a file",
		},
	}
	v2 = pack{
		mods: map[string]string{"alpha": "alpha-2", "new": "new-1", "edited": "edited-1"},
		files: map[string]string{
			"common/config/a.toml": "a=2", "common/config/b.toml": "b=2", "common/config/same.toml": "s",
			"common/server.properties": "common", "server/server.properties": "server",
			"common/swap/inside": "now a folder", "common/dir": "now a file",
		},
	}
)

// userEdits are changes a server owner makes between the two installs.
var userEdits = map[string]string{
	"config/a.toml": "a=mine", "config/b.toml.new": "my notes", "mods/edited.jar": "patched",
	"mods/manual.jar": "added by hand", "world/level.dat": "precious",
}

func TestFirstInstallAndUpdate(t *testing.T) {
	dir := t.TempDir()
	res := mustInstall(t, dir, v1)
	if !res.Changed {
		t.Fatal("first install reports no change")
	}
	if got := game(t, dir)["server.properties"]; got != "server" {
		t.Fatalf("side file = %q", got)
	}
	if again := mustInstall(t, dir, v1); again.Changed || len(again.Warnings) != 0 {
		t.Fatalf("second run changed=%v warnings=%v", again.Changed, again.Warnings)
	}

	put(t, dir, userEdits)
	res = mustInstall(t, dir, v2)
	want := map[string]string{
		"config/a.toml": "a=mine", "config/a.toml.new": "a=2", "config/b.toml": "b=2", "config/b.toml.new": "my notes",
		"config/same.toml": "s", "server.properties": "server", "swap/inside": "now a folder", "dir": "now a file",
		"mods/alpha.jar": "alpha-2", "mods/new.jar": "new-1", "mods/edited.jar": "edited-1",
		"mods/manual.jar": "added by hand", "world/level.dat": "precious",
	}
	if got := game(t, dir); !maps.Equal(got, want) {
		t.Fatalf("game = %v\nwant %v", got, want)
	}
	all := tree(t, dir)
	if all[".packdex/backup/20260102-030405/mods/edited.jar"] != "patched" {
		t.Fatalf("no backup: %v", all)
	}
	if len(res.Warnings) != 2 {
		t.Fatalf("warnings = %v", res.Warnings)
	}
	state, _, err := ReadState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if state.Files["config/a.toml"].SHA512 != sum("a=2") {
		t.Fatal("state must record the wanted hash of a kept file")
	}

	// The same pack again says nothing and keeps the edit.
	again := mustInstall(t, dir, v2)
	if again.Changed || len(again.Warnings) != 0 || !maps.Equal(game(t, dir), want) {
		t.Fatalf("repeat changed=%v warnings=%v", again.Changed, again.Warnings)
	}
}

func TestBackupsAreNeverOverwritten(t *testing.T) {
	dir := t.TempDir()
	mustInstall(t, dir, v1)
	for _, content := range []string{"first", "second"} {
		put(t, dir, map[string]string{"mods/edited.jar": content})
		mustInstall(t, dir, v1)
	}
	all := tree(t, dir)
	first := all[".packdex/backup/20260102-030405/mods/edited.jar"]
	second := all[".packdex/backup/20260102-030405-2/mods/edited.jar"]
	if first != "first" || second != "second" {
		t.Fatalf("backups = %q, %q", first, second)
	}
}

func TestOverwriteKeepsABackup(t *testing.T) {
	dir := t.TempDir()
	mustInstall(t, dir, v1)
	put(t, dir, map[string]string{"config/a.toml": "mine"})
	opts, _ := options(t, dir, v1)
	opts.Wanted.Overwrite = true
	if _, err := Install(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	all := tree(t, dir)
	if all["config/a.toml"] != "a=1" || all[".packdex/backup/20260102-030405/config/a.toml"] != "mine" {
		t.Fatalf("tree = %v", all)
	}
}

func TestDownloadFailureChangesNothing(t *testing.T) {
	dir := t.TempDir()
	mustInstall(t, dir, v1)
	before := tree(t, dir)
	opts, fetcher := options(t, dir, v2)
	fetcher.err = errors.New("offline")
	if _, err := Install(context.Background(), opts); err == nil {
		t.Fatal("no error")
	}
	if got := tree(t, dir); !maps.Equal(got, before) {
		t.Fatalf("changed: %v", got)
	}
}

func TestCorruptDownloadIsRejected(t *testing.T) {
	dir := t.TempDir()
	opts, fetcher := options(t, dir, v1)
	fetcher.blobs["alpha.jar"] = "something else"
	_, err := Install(context.Background(), opts)
	wantCode(t, err, "integrity")
	if got := game(t, dir); len(got) > 1 {
		t.Fatalf("files written: %v", got)
	}
}

func TestEditDuringDownloadAborts(t *testing.T) {
	dir := t.TempDir()
	mustInstall(t, dir, v1)
	opts, fetcher := options(t, dir, v2)
	fetcher.during = func() { put(t, dir, map[string]string{"config/b.toml": "typed just now"}) }
	_, err := Install(context.Background(), opts)
	wantCode(t, err, "conflict")
	if got := game(t, dir); got["config/b.toml"] != "typed just now" || got["mods/alpha.jar"] != "alpha-1" {
		t.Fatalf("game = %v", got)
	}
}

func TestBlockedPathsStopEarly(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"folder where a file goes": {"config/a.toml/keep": "x"},
		"file where a folder goes": {"config": "x"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			put(t, dir, files)
			opts, _ := options(t, dir, v1)
			_, err := Install(context.Background(), opts)
			wantCode(t, err, "conflict")
			if got := game(t, dir); !maps.Equal(got, files) {
				t.Fatalf("game = %v", got)
			}
		})
	}
}

func TestSymlinkOutOfTheGameIsRefused(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "config")); err != nil {
		t.Skip("no symlinks here")
	}
	opts, _ := options(t, dir, v1)
	_, err := Install(context.Background(), opts)
	wantCode(t, err, "unsafe_path")
	if got := tree(t, outside); len(got) > 1 {
		t.Fatalf("wrote outside: %v", got)
	}
}

func TestSideMismatch(t *testing.T) {
	dir := t.TempDir()
	mustInstall(t, dir, v1)
	opts, _ := options(t, dir, v1)
	opts.Wanted.Side = "client"
	_, err := Install(context.Background(), opts)
	wantCode(t, err, "conflict")
}

func TestLockIsExclusiveAndLeftoversDoNotBlock(t *testing.T) {
	dir := t.TempDir()
	first, err := Acquire(dir)
	if err != nil {
		t.Fatal(err)
	}
	opts, _ := options(t, dir, v1)
	_, err = Install(context.Background(), opts)
	wantCode(t, err, "conflict")
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	// The lock file is still there, as after a killed process.
	if _, err := Install(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
}

func TestDryRunWritesNothing(t *testing.T) {
	dir := t.TempDir()
	opts, _ := options(t, filepath.Join(dir, "server"), v1)
	opts.DryRun = true
	res, err := Install(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Changed || len(res.Actions) != len(opts.Wanted.Files) {
		t.Fatalf("result = %+v", res)
	}
	if got := tree(t, dir); len(got) > 1 {
		t.Fatalf("wrote %v", got)
	}
}

func TestFailedApplyIsUndone(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs folder permissions to apply")
	}
	dir := t.TempDir()
	mustInstall(t, dir, v1)
	put(t, dir, userEdits)
	before := game(t, dir)
	// world/ is untouched; a read-only config/ fails in the middle of the swap.
	locked := filepath.Join(dir, "config")
	if err := os.Chmod(locked, 0o500); err != nil { //nolint:gosec // test folder
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) }) //nolint:gosec // test folder
	opts, _ := options(t, dir, v2)
	if _, err := Install(context.Background(), opts); err == nil {
		t.Fatal("no error")
	}
	if got := game(t, dir); !maps.Equal(got, before) {
		t.Fatalf("not undone: %v\nwant %v", got, before)
	}
	if exists(filepath.Join(dir, metaDir, transactionName)) {
		t.Fatal("transaction left behind")
	}
}

// killAt stops the run at the n-th step, like a killed process.
func killAt(n int) func(string) error {
	seen := 0
	return func(step string) error {
		seen++
		if seen == n {
			return errors.New("killed at " + step)
		}
		return nil
	}
}

func TestKillAtEveryStep(t *testing.T) {
	cases := map[string]struct {
		before *pack
		edits  map[string]string
		after  pack
	}{
		"first install": {before: nil, edits: nil, after: v1},
		"update":        {before: &v1, edits: nil, after: v2},
		"edited config": {before: &v1, edits: userEdits, after: v2},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			prepare := func() string {
				dir := t.TempDir()
				if tc.before != nil {
					mustInstall(t, dir, *tc.before)
				}
				put(t, dir, tc.edits)
				return dir
			}
			clean := prepare()
			mustInstall(t, clean, tc.after)
			want := tree(t, clean)
			for n := 1; ; n++ {
				dir := prepare()
				opts, _ := options(t, dir, tc.after)
				opts.hook = killAt(n)
				if _, err := Install(context.Background(), opts); err == nil {
					if n < 8 {
						t.Fatalf("only %d steps", n)
					}
					return
				}
				// A kill during recovery must be recoverable too.
				opts.hook = killAt(2)
				_, _ = Install(context.Background(), opts)
				opts.hook = nil
				if _, err := Install(context.Background(), opts); err != nil {
					t.Fatal("step " + strconv.Itoa(n) + ": " + err.Error())
				}
				if got := tree(t, dir); !maps.Equal(got, want) {
					t.Fatalf("step %d: tree = %v\nwant %v", n, got, want)
				}
			}
		})
	}
}

func TestRecoveryKeepsFilesChangedWhileInterrupted(t *testing.T) {
	dir := t.TempDir()
	mustInstall(t, dir, v1)
	opts, _ := options(t, dir, v2)
	opts.hook = func(step string) error {
		if step == "transaction" {
			return errors.New("kill")
		}
		return nil
	}
	if _, err := Install(context.Background(), opts); err == nil {
		t.Fatal("not killed")
	}
	put(t, dir, map[string]string{"config/b.toml": "edited meanwhile", "mods/new.jar": "dropped in by hand"})
	opts.hook, opts.DryRun = nil, true
	dry, err := Install(context.Background(), opts)
	if err != nil || !dry.Interrupted {
		t.Fatalf("dry run = %+v, %v", dry, err)
	}
	opts.DryRun = false
	res, err := Install(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	all := tree(t, dir)
	backup := ".packdex/backup/20260102-030405/"
	if !res.Recovered || all[backup+"config/b.toml"] != "edited meanwhile" ||
		all[backup+"mods/new.jar"] != "dropped in by hand" || all["mods/new.jar"] != "new-1" {
		t.Fatalf("recovered=%v tree=%v", res.Recovered, all)
	}
}

// A failed repair changes no state, and must still be undone.
func TestFailedRepairIsUndone(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs folder permissions to apply")
	}
	dir := t.TempDir()
	mustInstall(t, dir, v1)
	put(t, dir, map[string]string{"mods/edited.jar": "patched"})
	if err := os.Remove(filepath.Join(dir, "config", "same.toml")); err != nil {
		t.Fatal(err)
	}
	put(t, dir, map[string]string{"config/same.toml.keep": "x"})
	opts, _ := options(t, dir, pack{mods: v1.mods, files: v1.files})
	opts.Wanted.Overwrite = true
	before := game(t, dir)
	locked := filepath.Join(dir, "config")
	if err := os.Chmod(locked, 0o500); err != nil { //nolint:gosec // test folder
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) }) //nolint:gosec // test folder
	if _, err := Install(context.Background(), opts); err == nil {
		t.Fatal("no error")
	}
	if got := game(t, dir); !maps.Equal(got, before) || exists(filepath.Join(dir, metaDir, transactionName)) {
		t.Fatalf("not undone: %v", got)
	}
}
