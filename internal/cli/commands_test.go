package cli_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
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
	"github.com/rigerc/packdex/internal/model"
)

// servedPack is a pack folder in front of the given services.
func servedPack(t *testing.T, handler http.Handler) editPack {
	t.Helper()
	p := newEditPack(t)
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	to, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	p.env.Endpoints = app.Endpoints{
		ModDex: server.URL + "/moddex", Modrinth: server.URL + "/v2",
		CurseForge: server.URL + "/cf", GitHub: server.URL + "/gh", Transport: redirect{to},
	}
	return p
}

func (p editPack) both(t *testing.T) string {
	t.Helper()
	var out []string
	for _, name := range []string{"packdex.toml", "packdex.lock"} {
		data, err := os.ReadFile(filepath.Join(p.dir, name)) // #nosec G304 -- a file of the test pack
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		out = append(out, string(data))
	}
	return strings.Join(out, "\x00")
}

type result struct {
	Schema   int             `json:"schema"`
	OK       bool            `json:"ok"`
	Degraded bool            `json:"degraded"`
	Data     map[string]any  `json:"data"` //nolint:antislop // any command's data
	Warnings []model.Warning `json:"warnings"`
	Error    *struct {
		Code    model.Code `json:"code"`
		Entries []string   `json:"entries"`
	} `json:"error"`
}

// one requires stdout to be exactly one object (SPEC section 8).
func one(t *testing.T, stdout string) result {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(stdout))
	dec.DisallowUnknownFields()
	var got struct {
		result
		Error json.RawMessage `json:"error"`
	}
	if err := dec.Decode(&got); err != nil {
		t.Fatalf("%v in %q", err, stdout)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		t.Fatalf("more than one object: %q", stdout)
	}
	out := got.result
	if got.Error != nil {
		if err := json.Unmarshal(got.Error, &out.Error); err != nil {
			t.Fatal(err)
		}
	}
	if out.Schema != 1 || out.Data == nil && strings.Contains(stdout, `"data": null`) || out.Warnings == nil || out.OK == (out.Error != nil) {
		t.Fatalf("bad envelope: %s", stdout)
	}
	return out
}

func TestExitCodes(t *testing.T) {
	t.Parallel()
	// SPEC section 8.
	for want, codes := range map[int][]model.Code{
		1: {model.CodeInternal},
		2: {model.CodeUsage, model.CodePackAmbiguous},
		3: {model.CodePackNotFound, model.CodeManifestInvalid, model.CodeLockInvalid, model.CodeLockStale, model.CodeStateInvalid, model.CodeFormatTooNew, model.CodeImportInvalid},
		4: {model.CodeNoVersion, model.CodeConflict, model.CodeAmbiguous, model.CodeNotFound, model.CodeLoaderUnsatisfied},
		5: {model.CodeNetwork, model.CodePlatform, model.CodeUnauthorized, model.CodeRateLimited, model.CodeKeyMissing, model.CodeManualDownload},
		6: {model.CodeIntegrity, model.CodeUnsafePath},
		7: {model.CodeBundleBlocked, model.CodeStrict, model.CodeUpdatesFound, model.CodeEULA},
		8: {model.CodeServerFailed},
	} {
		for _, code := range codes {
			err := &model.Error{Code: code, Message: "m", Hint: "", Entries: nil, Err: nil}
			if got := cli.ExitCode(err); got != want {
				t.Errorf("%s: exit %d, want %d", code, got, want)
			}
		}
	}
	if cli.ExitCode(nil) != 0 || cli.ExitCode(errors.New("x")) != 1 {
		t.Error("nil and plain errors")
	}
}

func TestJSONFailures(t *testing.T) {
	t.Parallel()
	p := servedPack(t, http.NotFoundHandler())
	before := p.both(t)
	for _, c := range []struct {
		args []string
		exit int
		code model.Code
	}{
		{[]string{"nonsense", "--json"}, 2, model.CodeUsage},
		{[]string{"ls", "--bogus", "--json"}, 2, model.CodeUsage},
		{[]string{"rm", "--json"}, 2, model.CodeUsage},
		{[]string{"ls", "--json", "--catalog", "bogus"}, 2, model.CodeUsage},
		{[]string{"rm", "nope", "--json"}, 4, model.CodeNotFound},
		{[]string{"update", "nope", "--json"}, 4, model.CodeNotFound},
		{[]string{"pin", "nope", "--json"}, 4, model.CodeNotFound},
		{[]string{"pair", "nope", "--json"}, 4, model.CodeNotFound},
		{[]string{"add", "nope", "--json"}, 4, model.CodeNotFound},
		{[]string{"add", "--missing", "jei", "--json"}, 2, model.CodeUsage},
		{[]string{"add", "--missing", "--pin", "1", "--json"}, 2, model.CodeUsage},
		{[]string{"export", "nowhere", "--json"}, 2, model.CodeUsage},
		{[]string{"capture", "--json"}, 3, model.CodeStateInvalid},
		{[]string{"init", "--json"}, 2, model.CodeUsage},
		{[]string{"import", "nothing.mrpack", "--json"}, 0, ""},
		{[]string{"config", "get", "nope", "--json"}, 2, model.CodeUsage},
		{[]string{"config", "set", "nope", "s3cret", "--json"}, 2, model.CodeUsage},
	} {
		code, stdout, stderr := p.run(c.args...)
		got := one(t, stdout)
		if strings.Contains(stdout+stderr, "s3cret") {
			t.Errorf("%v printed the secret", c.args)
		}
		// The import case only has to fail; SPEC does not fix its code.
		if c.exit == 0 {
			if got.OK || code == 0 {
				t.Errorf("%v succeeded", c.args)
			}
			continue
		}
		if code != c.exit || got.OK || got.Error.Code != c.code {
			t.Errorf("%v: exit %d %s, want %d %s", c.args, code, stdout, c.exit, c.code)
		}
	}
	if p.both(t) != before {
		t.Fatal("a failed command wrote")
	}
}

func TestBadFiles(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		file, content string
		exit          int
	}{
		"config":            {"config.toml", "format = 1\nconcurrency = 99\n", 2},
		"config with a key": {"config.toml", "format = 1\n[credentials]\ncurseforge_api_key = \"s3cret\n", 2},
		"manifest":          {"packdex.toml", "format = 1\nunknown = 1\n", 3},
		"newer manifest":    {"packdex.toml", "format = 2\n", 3},
		"lock":              {"packdex.lock", "{", 3},
	} {
		p := newEditPack(t)
		if err := os.WriteFile(filepath.Join(p.dir, c.file), []byte(c.content), 0o600); err != nil {
			t.Fatal(err)
		}
		before := p.both(t)
		code, stdout, stderr := p.run("add", "mine.jar", "--json")
		one(t, stdout)
		if code != c.exit || p.both(t) != before || strings.Contains(stdout+stderr, "s3cret") {
			t.Errorf("%s: exit %d, want %d: %s", name, code, c.exit, stdout)
		}
	}
}

func TestUnreachableServices(t *testing.T) {
	t.Parallel()
	const secret = "s3cret-token"
	// Services that repeat whatever credential they were sent.
	p := servedPack(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"`+r.Header.Get("Authorization")+r.Header.Get("x-api-key")+`","hint":"no"}`) // #nosec G705 -- a fake service, echoing on purpose
	}))
	p.env.Getenv = func(name string) string {
		switch name {
		case "CURSEFORGE_API_KEY", "MODRINTH_TOKEN", "MODDEX_TOKEN", "GITHUB_TOKEN":
			return secret
		}
		return ""
	}
	before := p.both(t)
	for _, args := range [][]string{
		{"add", "sodium"},
		{"add", "cf:sodium", "--json"},
		{"add", "https://github.com/o/r", "--json"},
		{"info", "mr:sodium", "--json"},
		{"info", "cf:sodium"},
		{"search", "sodium", "--json"},
		{"search", "sodium", "--catalog", "moddex"},
		{"config", "list"},
		{"config", "list", "--json"},
	} {
		code, stdout, stderr := p.run(args...)
		if strings.Contains(stdout+stderr, secret) {
			t.Errorf("%v printed a credential: %s%s", args, stdout, stderr)
		}
		if args[0] != "config" && code == 0 {
			t.Errorf("%v succeeded: %s", args, stdout)
		}
	}
	if p.both(t) != before {
		t.Fatal("a failed command wrote")
	}
}

func TestGitCredentialsAreNotPrinted(t *testing.T) {
	t.Parallel()
	p := newEditPack(t)
	p.env.Dir = t.TempDir()
	// Port 1 on the loopback refuses the connection; nothing leaves the machine.
	code, stdout, stderr := p.run("install", "https://user:s3cret@127.0.0.1:1/pack.git", "--json")
	got := one(t, stdout)
	if code == 0 || got.OK || strings.Contains(stdout+stderr, "s3cret") {
		t.Fatalf("exit %d: %s%s", code, stdout, stderr)
	}
}

// jarBytes is a mod jar for the served files.
func jarBytes(t *testing.T, modID string) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	w, err := z.Create("META-INF/neoforge.mods.toml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(w, "[[mods]]\nmodId = \""+modID+"\"\n"); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// twin names a different project on each platform, as far as ModDex knows. The
// text from the services tries to move the cursor.
func twin(t *testing.T) *http.ServeMux {
	t.Helper()
	jar := jarBytes(t, "twin")
	sums := hashes(string(jar))
	version := `{"id":"VVVVVVVV","project_id":"PPPPPPPP","name":"1","version_number":"1.0","version_type":"release",` +
		`"date_published":"2026-01-01T00:00:00Z","game_versions":["1.21.1"],"loaders":["neoforge"],"dependencies":[],` +
		`"files":[{"hashes":{"sha1":"` + sums["sha1"] + `","sha512":"` + sums["sha512"] + `"},"primary":true,` +
		`"url":"https://cdn.modrinth.com/data/twin.jar","filename":"twin.jar","size":` + jsonInt(t, len(jar)) + `}]}`
	const listed = `"id":7,"name":"Twin\u001b[2J","slug":"twin","type":"mod","summary":"two\u001bfaces",` +
		`"modrinth":{"id":"PPPPPPPP","slug":"twin","url":"https://modrinth.com/mod/twin"},` +
		`"rating":{"average":4.5,"count":3},"links":{"web":"https://moddex.gg/twin","reviews":"https://moddex.gg/twin/reviews"},` +
		`"license":{"name":"MIT"},"about":{"disclosures":[{"kind":"telemetry","label":"phones home"}],"archived":{"source":"modrinth"}},` +
		`"available":false`
	mux := http.NewServeMux()
	reply := func(pattern, body string) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) })
	}
	mux.HandleFunc("GET /moddex/api/v2/lookup", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = io.WriteString(w, `{"code":"conflict"}`)
	})
	reply("GET /moddex/api/v2/lookup/modrinth/{ref}", `{"data":{`+listed+`}}`)
	reply("GET /moddex/api/v2/projects/7", `{"data":{`+listed+`}}`)
	reply("GET /moddex/api/v2/projects", `{"data":[{`+listed+`}]}`)
	reply("GET /moddex/api/v2/projects/7/files", `{"data":[],"meta":{"last_page":1}}`)
	reply("GET /v2/project/{id}", `{"id":"PPPPPPPP","slug":"twin","project_type":"mod","title":"Twin","client_side":"required","server_side":"required","loaders":["neoforge"],"license":{"id":"MIT"}}`)
	reply("GET /v2/project/{id}/version", `[`+version+`]`)
	mux.HandleFunc("GET /data/twin.jar", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(jar) })
	return mux
}

func jsonInt(t *testing.T, n int) string {
	t.Helper()
	data, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestAmbiguousAdd(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		args        []string
		interactive bool
		stdin       string
		exit        int
	}{
		"no terminal":  {[]string{"add", "twin"}, false, "1\n", 4},
		"json":         {[]string{"add", "twin", "--json"}, true, "1\n", 4},
		"yes":          {[]string{"add", "twin", "--yes"}, true, "1\n", 4},
		"bad answer":   {[]string{"add", "twin"}, true, "9\n", 4},
		"end of input": {[]string{"add", "twin"}, true, "", 4},
		"chosen":       {[]string{"add", "twin"}, true, "1\n", 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := servedPack(t, twin(t))
			p.env.Interactive, p.env.StdinTerminal, p.env.Stdin = c.interactive, c.interactive, strings.NewReader(c.stdin)
			before := p.both(t)
			code, stdout, stderr := p.run(c.args...)
			if code != c.exit {
				t.Fatalf("exit %d, want %d\n%s%s", code, c.exit, stdout, stderr)
			}
			if c.exit == 0 {
				if !strings.Contains(stdout, "added    twin 1.0 from modrinth") || !strings.Contains(stderr, "1) mr:twin") {
					t.Fatalf("%s%s", stdout, stderr)
				}
				return
			}
			if p.both(t) != before || !strings.Contains(stdout+stderr, "mr:twin") {
				t.Fatalf("%s%s", stdout, stderr)
			}
		})
	}
}

func TestSearchAndInfoText(t *testing.T) {
	t.Parallel()
	p := servedPack(t, twin(t))
	for _, c := range []struct {
		args []string
		want []string
	}{
		{[]string{"search", "twin"}, []string{"[moddex]", "rating: 4.5 (3) - Reviews from ModDex: https://moddex.gg/twin/reviews"}},
		{[]string{"info", "mr:twin"}, []string{
			"license: MIT", "modrinth: https://modrinth.com/mod/twin", "archived: yes", "delisted: yes",
			"disclosure: telemetry: phones home", "Reviews from ModDex",
		}},
		{[]string{"info", "mr:twin", "--catalog", "direct"}, []string{"rating: unavailable", "disclosures: unavailable", "delisted: unavailable"}},
	} {
		code, stdout, stderr := p.run(c.args...)
		if code != 0 || strings.ContainsRune(stdout, '\x1b') {
			t.Fatalf("%v: exit %d, %q %s", c.args, code, stdout, stderr)
		}
		for _, want := range c.want {
			if !strings.Contains(stdout, want) {
				t.Errorf("%v: no %q in %s", c.args, want, stdout)
			}
		}
	}
	// Unknown is null, not absent or false (SPEC section 8 envelope).
	_, stdout, _ := p.run("info", "mr:twin", "--catalog", "direct", "--json")
	got := one(t, stdout)
	for _, key := range []string{"rating", "delisted", "disclosures"} {
		if v, ok := got.Data[key]; !ok || v != nil {
			t.Errorf("%s = %v", key, v)
		}
	}
}

func TestModDexDownIsDegraded(t *testing.T) {
	t.Parallel()
	services := twin(t)
	p := servedPack(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/moddex/") {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		services.ServeHTTP(w, r)
	}))
	code, stdout, _ := p.run("add", "mr:twin", "--json")
	got := one(t, stdout)
	if code != 0 || !got.OK || !got.Degraded || len(got.Warnings) == 0 || got.Warnings[0].Code != "catalog_unavailable" {
		t.Fatalf("exit %d: %s", code, stdout)
	}
	// --catalog moddex does not fall back.
	before := p.both(t)
	code, stdout, _ = p.run("search", "twin", "--catalog", "moddex", "--json")
	if got := one(t, stdout); code != 5 || got.OK || p.both(t) != before {
		t.Fatalf("exit %d: %s", code, stdout)
	}
}

// The life of a served entry, as a person reads it.
func TestChangeText(t *testing.T) {
	t.Parallel()
	p := servedPack(t, twin(t))
	p.env.Interactive, p.env.StdinTerminal = true, true
	for _, step := range []struct {
		args []string
		want string
	}{
		{[]string{"add", "mr:twin", "--dry-run"}, "Dry run: nothing was written"},
		{[]string{"add", "mr:twin"}, "added    twin 1.0 from modrinth"},
		{[]string{"pin", "twin"}, "twin is pinned to 1.0"},
		{[]string{"update"}, "skipped  twin: pinned to 1.0"},
		{[]string{"pin", "twin", "--remove"}, "twin is no longer pinned"},
		{[]string{"install", "--dry-run"}, "Dry run: 1 changes"},
		{[]string{"install"}, "Installed into"},
		{[]string{"install"}, "No changes"},
		{[]string{"capture"}, "Nothing to capture"},
		{[]string{"export", "modrinth", "--check"}, "Check passed: modrinth export"},
		{[]string{"rm", "twin"}, "removed  twin"},
	} {
		code, stdout, stderr := p.run(step.args...)
		if code != 0 || !strings.Contains(stdout, step.want) {
			t.Fatalf("%v: exit %d\nstdout: %s\nstderr: %s", step.args, code, stdout, stderr)
		}
	}
}

// Not parallel: it points the default config folder elsewhere.
func TestDefaultConfigPath(t *testing.T) {
	home := t.TempDir()
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "AppData", "USERPROFILE"} {
		t.Setenv(name, home)
	}
	p := newEditPack(t)
	p.env.ConfigPath = ""
	code, stdout, stderr := p.run("config", "path")
	if code != 0 || !strings.HasPrefix(stdout, home) {
		t.Fatalf("exit %d: %s%s", code, stdout, stderr)
	}
}
