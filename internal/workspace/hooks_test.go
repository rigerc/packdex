package workspace_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// hookRepo is a workspace in a repository with its hooks on, and a packdex on
// PATH that only says that it ran.
type hookRepo struct {
	t   *testing.T
	dir string
}

func newHookRepo(t *testing.T, sub string) hookRepo {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake packdex is a shell script")
	}
	for _, name := range []string{"git", "bash"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skipf("no %s on PATH", name)
		}
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "packdex"), []byte("#!/bin/sh\necho \"BUILD $*\"\nexit ${FAIL:-0}\n"), 0o700); err != nil { //nolint:gosec // a test program
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, kind := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+kind+"_NAME", "t")
		t.Setenv("GIT_"+kind+"_EMAIL", "t@example.com")
	}
	top := t.TempDir()
	r := hookRepo{t: t, dir: filepath.Join(top, sub)}
	apply(t, r.dir, "")
	r.git("init", "-b", "main", top)
	r.git("config", "core.hooksPath", filepath.ToSlash(filepath.Join(sub, ".githooks")))
	return r
}

func (r hookRepo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", args...) //nolint:gosec // test commands
	cmd.Dir = r.dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// commit writes a file and commits everything, and returns what Git and the
// hooks said.
func (r hookRepo) commit(path string, args ...string) string {
	r.t.Helper()
	full := filepath.Join(r.dir, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(path+strings.Join(args, " ")), 0o600); err != nil {
		r.t.Fatal(err)
	}
	r.git("add", "-A")
	return r.git(append([]string{"commit", "-m", path}, args...)...)
}

func builds(t *testing.T, when, out string, want int) {
	t.Helper()
	if got := strings.Count(out, "BUILD site"); got != want {
		t.Errorf("%s: %d builds, want %d:\n%s", when, got, want, out)
	}
}

func TestHooksRebuildTheSite(t *testing.T) {
	for _, sub := range []string{".", "nested"} {
		t.Run(sub, func(t *testing.T) {
			r := newHookRepo(t, sub)
			builds(t, "first commit without a pack", r.commit("notes.txt"), 0)
			builds(t, "a new pack", r.commit("packs/a/packdex.toml"), 1)
			builds(t, "outside packs", r.commit("docs/x.md"), 0)
			builds(t, "amend", r.commit("packs/a/files/x", "--amend"), 1)

			r.git("switch", "-c", "other")
			r.commit("packs/a/files/other")
			r.git("switch", "main")
			r.commit("docs/main.md")
			builds(t, "merge", r.git("merge", "--no-edit", "other"), 1)

			r.git("switch", "-c", "topic")
			r.commit("docs/one.md")
			r.commit("docs/two.md")
			r.git("switch", "main")
			r.commit("packs/a/files/upstream")
			r.git("switch", "topic")
			builds(t, "rebase onto a pack change", r.git("rebase", "main"), 1)

			r.git("switch", "main")
			builds(t, "fast-forward", r.git("merge", "topic"), 0)
		})
	}
}

// TestHooksNeverFail: a build that fails leaves the commit and says so.
func TestHooksNeverFail(t *testing.T) {
	r := newHookRepo(t, ".")
	t.Setenv("FAIL", "1")
	out := r.commit("packs/a/packdex.toml")
	if !strings.Contains(out, "The site was not rebuilt") {
		t.Errorf("no message:\n%s", out)
	}
}
