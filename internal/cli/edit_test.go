package cli_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/cli"
)

// editPack is a pack folder with a jar beside it and no platform that answers.
type editPack struct {
	dir string
	env cli.Env
}

func newEditPack(t *testing.T) editPack {
	t.Helper()
	server := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(server.Close)
	to, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	var jar bytes.Buffer
	z := zip.NewWriter(&jar)
	meta, err := z.Create("META-INF/neoforge.mods.toml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(meta, "[[mods]]\nmodId = \"mine\"\ndisplayName = \"Mine & Yours\"\n"); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	files := map[string][]byte{
		"mine.jar":     jar.Bytes(),
		"packdex.toml": []byte("format = 1\nname = \"T\"\nversion = \"1\"\nminecraft = \"1.21.1\"\n[loader]\nname = \"neoforge\"\nversion = \"21.1.200\"\n"),
		"config.toml":  []byte("format = 1\ncache_dir = '" + t.TempDir() + "'\n"),
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var env cli.Env
	env.Version, env.Dir, env.ConfigPath = "test", dir, filepath.Join(dir, "config.toml")
	env.Stdin, env.Getenv = strings.NewReader(""), func(string) string { return "" }
	env.Endpoints = app.Endpoints{ModDex: server.URL, Modrinth: server.URL, CurseForge: server.URL, GitHub: server.URL, Transport: redirect{to}}
	return editPack{dir: dir, env: env}
}

func (p editPack) run(args ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	env := p.env
	env.Stdout, env.Stderr = &out, &errOut
	code = cli.Run(context.Background(), env, args)
	return code, out.String(), errOut.String()
}

func TestEditCommands(t *testing.T) {
	p := newEditPack(t)
	for _, step := range []struct {
		args []string
		code int
		out  string
	}{
		{[]string{"add", "mine.jar"}, 0, "added    mine mine from local, pairing none"},
		{[]string{"add", "mine"}, 0, "mine is already in the pack"},
		{[]string{"why", "mine"}, 0, "mine: requested"},
		{[]string{"why", "nope"}, 4, ""},
		{[]string{"audit"}, 0, "mine: missing_license"},
		{[]string{"audit", "--strict"}, 7, "mine: missing_license"},
		{[]string{"update", "--check"}, 0, "Everything is up to date"},
		{[]string{"update", "mine", "--minecraft", "1.21.4"}, 2, ""},
		{[]string{"update", "--drop-missing"}, 2, ""},
		{[]string{"update", "--minecraft", "1.19"}, 2, ""},
		{[]string{"update", "--minecraft", "1.21.1"}, 0, "The pack already has these versions"},
		{[]string{"update", "--loader-version", "21.1.205", "--check"}, 7, "NeoForge 21.1.200 -> 21.1.205"},
		{[]string{"pair"}, 0, "Nothing to pair"},
		{[]string{"pair", "--file", "1"}, 2, ""},
		{[]string{"pin", "mine"}, 2, ""},
		{[]string{"search", "x", "--type", "world"}, 2, ""},
		{[]string{"info", "mine.jar"}, 2, ""},
		{[]string{"rm", "mine"}, 0, "removed  mine mine"},
	} {
		code, stdout, stderr := p.run(step.args...)
		if code != step.code || !strings.Contains(stdout, step.out) {
			t.Fatalf("%v: code %d, want %d\nstdout: %s\nstderr: %s", step.args, code, step.code, stdout, stderr)
		}
	}
}

func TestEditCommandsJSON(t *testing.T) {
	p := newEditPack(t)
	code, stdout, _ := p.run("add", "mine.jar", "--json", "--dry-run")
	var got struct {
		OK   bool          `json:"ok"`
		Data app.AddResult `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("%v in %s", err, stdout)
	}
	if code != 0 || !got.OK || !got.Data.DryRun || len(got.Data.Entries) != 1 || got.Data.Entries[0].Key != "mine" {
		t.Fatalf("code %d, %s", code, stdout)
	}
}
