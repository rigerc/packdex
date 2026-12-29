package install

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

// cleanEnv keeps the user's Git settings out of the tests.
func cleanEnv(t *testing.T) []string {
	t.Helper()
	home := t.TempDir()
	return []string{
		"PATH=" + os.Getenv("PATH"), "SystemRoot=" + os.Getenv("SystemRoot"), "HOME=" + home, "USERPROFILE=" + home,
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid",
	}
}

type remote struct {
	t    *testing.T
	env  []string
	bare string
	work string
}

func newRemote(t *testing.T, env []string) remote {
	t.Helper()
	r := remote{t: t, env: env, bare: filepath.Join(t.TempDir(), "r.git"), work: t.TempDir()}
	r.git(r.work, "init", "--quiet", "--bare", "--initial-branch=trunk", r.bare)
	r.git(r.work, "init", "--quiet", "--initial-branch=trunk")
	return r
}

func (r remote) git(dir string, args ...string) string {
	r.t.Helper()
	cmd := exec.CommandContext(context.Background(), "git", args...) //nolint:gosec // test arguments
	cmd.Dir, cmd.Env = dir, r.env
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r remote) commit(content string) string {
	r.t.Helper()
	put(r.t, r.work, map[string]string{"packdex.toml": content})
	r.git(r.work, "add", "-A")
	r.git(r.work, "commit", "--quiet", "-m", content)
	r.git(r.work, "push", "--quiet", "--force", r.bare, "HEAD")
	return r.git(r.work, "rev-parse", "HEAD")
}

func TestCheckout(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	env := cleanEnv(t)
	origin := newRemote(t, env)
	first := origin.commit("one")
	origin.git(origin.work, "tag", "-a", "v1", "-m", "v1")
	origin.git(origin.work, "push", "--quiet", origin.bare, "v1")
	second := origin.commit("two")
	origin.git(origin.work, "checkout", "--quiet", "-b", "side")
	branch := origin.commit("three")

	lock, err := Acquire(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lock.Close() })
	checkout := func(url, ref, commit, content string) Checkout {
		t.Helper()
		got, err := lock.Checkout(context.Background(), GitOptions{URL: url, Ref: ref, Git: "", Env: env})
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(got.Dir, "packdex.toml"))
		if err != nil || string(data) != content || got.Origin.Commit != commit {
			t.Fatalf("ref %q: %q %s, %v", ref, data, got.Origin.Commit, err)
		}
		return got
	}
	url := "file://" + filepath.ToSlash(origin.bare)
	got := checkout(url, "", second, "two")
	// Local edits and leftovers are reset.
	put(t, got.Dir, map[string]string{"packdex.toml": "edited", "junk": "x"})
	checkout(url, "v1", first, "one")
	if exists(filepath.Join(got.Dir, "junk")) {
		t.Fatal("untracked file survived")
	}
	checkout(url, "side", branch, "three")
	checkout(url, first, first, "one")
	checkout(url, first[:10], first, "one")

	// An update is fetched; a changed URL is cloned again.
	origin.git(origin.work, "checkout", "--quiet", "trunk")
	latest := origin.commit("four")
	checkout(url, "", latest, "four")
	moved := newRemote(t, env)
	other := moved.commit("moved")
	checkout(moved.bare, "", other, "moved")

	// A failure keeps the previous checkout.
	_, err = lock.Checkout(context.Background(), GitOptions{URL: url + "-missing", Ref: "", Git: "", Env: env})
	wantCode(t, err, model.CodeNetwork)
	data, err := os.ReadFile(filepath.Join(got.Dir, "packdex.toml"))
	if err != nil || string(data) != "moved" {
		t.Fatalf("old checkout = %q %v", data, err)
	}
	_, err = lock.Checkout(context.Background(), GitOptions{URL: url, Ref: "nope", Git: "", Env: env})
	wantCode(t, err, model.CodeNotFound)
}

func TestCheckoutRefusesAndRedacts(t *testing.T) {
	lock, err := Acquire(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lock.Close() })
	for _, tc := range [][2]string{
		{"-oProxyCommand=x", ""},
		{"--upload-pack=x", ""},
		{"ext::sh -c touch% x", ""},
		{"fd::1", ""},
		{"ftp://host/r", ""},
		{"ssh://-oProxyCommand=x/r", ""},
		{"git@-oProxyCommand=x:r", ""},
		{"https://host/r", "-x"},
		{"https://host/r", "a:b"},
		{"https://host/r", "+main"},
		{"https://host/r", "a..b"},
	} {
		_, err := lock.Checkout(context.Background(), GitOptions{URL: tc[0], Ref: tc[1], Git: "", Env: nil})
		wantCode(t, err, model.CodeUsage)
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	// Port 1 on loopback refuses at once; nothing leaves the machine.
	_, err = lock.Checkout(context.Background(), GitOptions{ //nolint:gosec // fake credentials to prove they are redacted
		URL: "http://someone:hunter2@127.0.0.1:1/r.git?key=sekrit", Ref: "", Git: "", Env: cleanEnv(t),
	})
	wantCode(t, err, model.CodeNetwork)
	for _, secret := range []string{"hunter2", "sekrit", "someone"} {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("leaked %s: %v", secret, err)
		}
	}
}
