package install

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

var committedLocal = "format = 1\nclient = \"" + rooted("/somewhere") + "\"\n"

// rooted makes a path that is absolute on this system from one with a leading
// slash, which alone is relative on Windows.
func rooted(path string) string {
	if runtime.GOOS == "windows" {
		return "C:" + path
	}
	return path
}

// repository makes a Git repository holding files, all added to the index.
func repository(t *testing.T, files map[string]string) (remote, GitOptions) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	env := cleanEnv(t)
	r := remote{t: t, env: env, bare: "", work: t.TempDir()}
	r.git(r.work, "init", "--quiet")
	put(t, r.work, files)
	r.git(r.work, "add", "-A", "-f")
	return r, GitOptions{URL: "", Ref: "", Git: "", Env: env}
}

func wantTracked(t *testing.T, packDir string, opts GitOptions, hint string) {
	t.Helper()
	got, err := readLocal(packDir, opts)
	if model.CodeOf(err) != model.CodeUnsafePath || got != (Local{}) {
		t.Fatalf("%s: got %+v, %v", packDir, got, err)
	}
	wantText(t, err, filepath.Join(packDir, ".packdex", "local.toml"), hint)
}

func wantText(t *testing.T, err error, texts ...string) {
	t.Helper()
	full := errorText(err)
	for _, text := range texts {
		if !strings.Contains(full, text) {
			t.Errorf("%q lacks %q", full, text)
		}
	}
}

func wantAccepted(t *testing.T, packDir string, opts GitOptions) {
	t.Helper()
	if _, err := readLocal(packDir, opts); err != nil {
		t.Fatalf("%s: %v", packDir, err)
	}
}

func TestTrackedLocalIsRefused(t *testing.T) {
	for _, prefix := range []string{"", "packs/one/", " spaced [1]*/"} {
		t.Run(prefix, func(t *testing.T) {
			if runtime.GOOS == "windows" && strings.Contains(prefix, "*") {
				t.Skip("not a Windows name")
			}
			r, opts := repository(t, map[string]string{prefix + ".packdex/local.toml": committedLocal})
			packDir := filepath.Join(r.work, filepath.FromSlash(prefix))
			wantTracked(t, packDir, opts, "git rm --cached "+prefix+".packdex/local.toml")

			// Staged is tracked, and so is a committed file that was changed.
			r.git(r.work, "commit", "--quiet", "-m", "c")
			put(t, packDir, map[string]string{".packdex/local.toml": "format = 1\n"})
			wantTracked(t, packDir, opts, "git rm --cached")

			// The advised command is enough.
			r.git(r.work, "rm", "--quiet", "--cached", "--", ":(literal)"+prefix+".packdex/local.toml")
			wantAccepted(t, packDir, opts)
		})
	}
}

func TestUntrackedLocalIsAccepted(t *testing.T) {
	// Another pack of the repository may be wrong without affecting this one.
	r, opts := repository(t, map[string]string{"other/.packdex/local.toml": committedLocal, "packdex.toml": "x"})
	put(t, r.work, map[string]string{".packdex/local.toml": committedLocal})
	got, err := readLocal(r.work, opts)
	if err != nil || got.Client != rooted("/somewhere") {
		t.Fatalf("got %+v %v", got, err)
	}

	plain := t.TempDir()
	put(t, plain, map[string]string{".packdex/local.toml": committedLocal})
	// Outside a repository git is not needed, and not started.
	wantAccepted(t, plain, GitOptions{URL: "", Ref: "", Git: "packdex-no-such-git", Env: nil})
}

func TestTrackedLocalOtherCase(t *testing.T) {
	r, opts := repository(t, map[string]string{".Packdex/Local.toml": committedLocal})
	if _, err := os.Stat(filepath.Join(r.work, ".packdex", "local.toml")); err != nil {
		// A case-sensitive file system: these are two files.
		put(t, r.work, map[string]string{".packdex/local.toml": committedLocal})
		wantAccepted(t, r.work, opts)
		// A hard link stands in for the single file of a system that ignores case.
		path := filepath.Join(r.work, ".packdex", "local.toml")
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := os.Link(filepath.Join(r.work, ".Packdex", "Local.toml"), path); err != nil {
			t.Skip("no hard links:", err)
		}
	}
	wantTracked(t, r.work, opts, "git rm --cached .Packdex/Local.toml")
}

func TestLinkedLocalIsRefused(t *testing.T) {
	link := func(t *testing.T, target, name string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(name), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, name); err != nil {
			t.Skip("no symlinks:", err)
		}
	}
	for name, links := range map[string][2]string{
		"folder": {"cfg", ".packdex"},
		"file":   {filepath.Join("..", "cfg", "local.toml"), filepath.Join(".packdex", "local.toml")},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			put(t, dir, map[string]string{"cfg/local.toml": committedLocal})
			link(t, links[0], filepath.Join(dir, links[1]))
			_, err := ReadLocal(dir)
			wantCode(t, err, model.CodeUnsafePath)
			var l Local
			wantCode(t, WriteLocal(dir, l.Set(model.SideClient, dir)), model.CodeUnsafePath)
			if got := tree(t, filepath.Join(dir, "cfg"))["local.toml"]; got != committedLocal {
				t.Errorf("written through the link: %q", got)
			}
		})
	}
}

func TestRepositoryAtMeta(t *testing.T) {
	r, opts := repository(t, map[string]string{"a": "a"})
	put(t, r.work, map[string]string{".packdex/local.toml": committedLocal, ".packdex/.git": "gitdir: ../elsewhere\n"})
	_, err := readLocal(r.work, opts)
	wantCode(t, err, model.CodeUnsafePath)
}

func TestTrackedThroughALinkedPackFolder(t *testing.T) {
	r, opts := repository(t, map[string]string{"pack/.packdex/local.toml": committedLocal})
	link := filepath.Join(t.TempDir(), "shortcut")
	if err := os.Symlink(filepath.Join(r.work, "pack"), link); err != nil {
		t.Skip("no symlinks:", err)
	}
	wantTracked(t, link, opts, "git rm --cached pack/.packdex/local.toml")
}

func TestUnprovableLocalIsRefused(t *testing.T) {
	r, opts := repository(t, map[string]string{"a": "a"})
	put(t, r.work, map[string]string{".packdex/local.toml": committedLocal})

	missing := opts
	missing.Git = "packdex-no-such-git"
	_, err := readLocal(r.work, missing)
	wantCode(t, err, model.CodeUnsafePath)
	wantText(t, err, "local.toml", "Install Git")

	put(t, r.work, map[string]string{".git/index": "not an index"})
	_, err = readLocal(r.work, opts)
	wantCode(t, err, model.CodeUnsafePath)
	wantText(t, err, "Repair the repository")
}

func TestTrackedCheckRunsNothingFromTheRepository(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell script")
	}
	r, opts := repository(t, map[string]string{".packdex/local.toml": committedLocal})
	marker := filepath.Join(t.TempDir(), "ran")
	script := filepath.Join(t.TempDir(), "hook")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ntouch '"+marker+"'\n"), 0o700); err != nil { //nolint:gosec // a test program
		t.Fatal(err)
	}
	r.git(r.work, "config", "core.fsmonitor", script)
	// Variables that would change what the pathspec matches are ignored.
	opts.Env = append(opts.Env, "GIT_LITERAL_PATHSPECS=1", "GIT_DIR="+t.TempDir())
	wantTracked(t, r.work, opts, "git rm --cached")
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Error("core.fsmonitor of the repository ran")
	}
}
