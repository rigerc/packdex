package app_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/app"
)

// gitSettings keeps the settings of the computer out of a test.
func gitSettings(t *testing.T, global string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git on PATH")
	}
	file := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(file, []byte(global), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", file)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

func hooksPath(t *testing.T, dir string) string {
	t.Helper()
	cmd := exec.Command("git", "config", "--local", "--get", "core.hooksPath")
	cmd.Dir = dir
	out, _ := cmd.Output()
	return strings.TrimSpace(string(out))
}

func repoIn(t *testing.T, q app.RepoRequest) (app.RepoResult, bool) {
	t.Helper()
	q.Environ = os.Environ()
	res, warnings, err := runRepo(t, "v1.2.3", q)
	if err != nil {
		t.Fatal(err)
	}
	warned := false
	for _, w := range warnings {
		warned = warned || w.Code == app.WarnRepoHooks
	}
	return res, warned
}

func TestRepoTurnsHooksOnInANewRepository(t *testing.T) {
	gitSettings(t, "")
	dir := filepath.Join(t.TempDir(), "ws")

	res, warned := repoIn(t, app.RepoRequest{Dir: dir, DryRun: true})
	if !res.HooksEnabled || warned || exists(t, dir) {
		t.Errorf("dry run: %+v warned %v", res, warned)
	}
	res, warned = repoIn(t, app.RepoRequest{Dir: dir})
	if !res.HooksEnabled || warned || res.HooksPath != ".githooks" || hooksPath(t, dir) != ".githooks" {
		t.Errorf("new repository: %+v warned %v", res, warned)
	}
	res, warned = repoIn(t, app.RepoRequest{Dir: dir})
	if !res.HooksEnabled || warned {
		t.Errorf("second run: %+v warned %v", res, warned)
	}
}

func TestRepoLeavesAnExistingRepository(t *testing.T) {
	gitSettings(t, "")
	root := t.TempDir()
	if out, err := exec.Command("git", "init", root).CombinedOutput(); err != nil { //nolint:gosec // a test folder
		t.Fatalf("git init: %s", out)
	}
	dir := filepath.Join(root, "ws")
	res, warned := repoIn(t, app.RepoRequest{Dir: dir})
	if res.HooksEnabled || warned || res.HooksPath != "ws/.githooks" || hooksPath(t, root) != "" {
		t.Errorf("existing repository: %+v warned %v", res, warned)
	}
}

func TestRepoKeepsAConfiguredHooksPath(t *testing.T) {
	gitSettings(t, "[core]\n\thooksPath = /elsewhere\n")
	dir := filepath.Join(t.TempDir(), "ws")
	res, warned := repoIn(t, app.RepoRequest{Dir: dir})
	if res.HooksEnabled || !warned || hooksPath(t, dir) != "" {
		t.Errorf("configured hooksPath: %+v warned %v", res, warned)
	}
}

// TestRepoDoesNotRunForeignHooks: a folder may bring hooks of its own.
func TestRepoDoesNotRunForeignHooks(t *testing.T) {
	gitSettings(t, "")
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".githooks"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".githooks", "pre-commit"), []byte("#!/bin/sh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, warned := repoIn(t, app.RepoRequest{Dir: dir})
	if res.HooksEnabled || !warned || hooksPath(t, dir) != "" {
		t.Errorf("foreign hook: %+v warned %v", res, warned)
	}
}

func TestRepoNoHooks(t *testing.T) {
	gitSettings(t, "")
	dir := filepath.Join(t.TempDir(), "ws")
	res, warned := repoIn(t, app.RepoRequest{Dir: dir, NoHooks: true})
	if res.HooksEnabled || warned || res.HooksPath != "" || hooksPath(t, dir) != "" {
		t.Errorf("--no-hooks: %+v warned %v", res, warned)
	}
	if exists(t, filepath.Join(dir, ".githooks")) || exists(t, filepath.Join(dir, "scripts", "rebuild-site.sh")) {
		t.Error("hook files were written")
	}
}
