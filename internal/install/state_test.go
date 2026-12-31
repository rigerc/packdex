package install

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/dlclark/regexp2"
	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/rigerc/packdex/internal/model"
)

type ecma struct{ re *regexp2.Regexp }

func (e ecma) MatchString(s string) bool { ok, err := e.re.MatchString(s); return err == nil && ok }
func (e ecma) String() string            { return e.re.String() }

func checkSchema(t *testing.T, name string, data []byte) {
	t.Helper()
	compiler := jsonschema.NewCompiler()
	compiler.UseRegexpEngine(func(s string) (jsonschema.Regexp, error) {
		re, err := regexp2.Compile(s, regexp2.ECMAScript)
		return ecma{re}, err
	})
	schema, err := compiler.Compile("../../spec/schemas/" + name)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if err := schema.Validate(doc); err != nil {
		t.Fatal(err)
	}
}

func example(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("../../spec/examples/server-state.json")
	if err != nil {
		t.Fatal(err)
	}
	return bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
}

func TestStateRoundTrip(t *testing.T) {
	s, err := ParseState(example(t))
	if err != nil {
		t.Fatal(err)
	}
	got, err := EncodeState(s)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, example(t)) {
		t.Fatalf("got:\n%s", got)
	}
	checkSchema(t, "state.schema.json", got)
	s.Pack.Origin.URL = "https://user:secret@example.com/r?token=secret"
	got, err = EncodeState(s)
	if err != nil || bytes.Contains(got, []byte("secret")) || !json.Valid(got) {
		t.Fatalf("credentials written: %v %s", err, got)
	}
}

// A version 1 file is read as it is and written as version 2.
func TestStateVersions(t *testing.T) {
	old := bytes.Replace(example(t), []byte(`"state_version": 2`), []byte(`"state_version": 1`), 1)
	checkSchema(t, "state.schema.json", old)
	s, err := ParseState(old)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := EncodeState(s); err != nil || !bytes.Equal(got, example(t)) {
		t.Fatalf("got: %v\n%s", err, got)
	}

	s.Pack.Origin = Origin{Type: OriginArchive, URL: "", Ref: "", Commit: "", Path: "/packs/my-pack-1.0.0-packdex.zip"}
	data, err := EncodeState(s)
	if err != nil {
		t.Fatal(err)
	}
	checkSchema(t, "state.schema.json", data)
	if again, err := ParseState(data); err != nil || again.Pack != s.Pack {
		t.Fatalf("got %+v, %v", again.Pack, err)
	}
	_, err = ParseState(bytes.Replace(data, []byte(`"state_version": 2`), []byte(`"state_version": 1`), 1))
	wantCode(t, err, model.CodeStateInvalid)
	s.Pack.Origin.Path = ""
	_, err = EncodeState(s)
	wantCode(t, err, model.CodeStateInvalid)
}

func TestStateStrict(t *testing.T) {
	base := string(example(t))
	replace := func(old, repl string) string { return strings.Replace(base, old, repl, 1) }
	tests := map[string]struct {
		data string
		code model.Code
	}{
		"not json":   {"{", model.CodeStateInvalid},
		"newer":      {replace(`"state_version": 2`, `"state_version": 3`), model.CodeFormatTooNew},
		"no version": {replace(`"state_version": 2`, `"state_version": 0`), model.CodeStateInvalid},
		"unknown":    {replace(`"side"`, `"extra": 1, "side"`), model.CodeStateInvalid},
		"case":       {replace(`"side"`, `"Side"`), model.CodeStateInvalid},
		"repeated":   {replace(`"side": "server"`, `"side": "server", "side": "server"`), model.CodeStateInvalid},
		"null":       {replace(`"version": "0.1.0"`, `"version": null`), model.CodeStateInvalid},
		"trailing":   {base + "{}", model.CodeStateInvalid},
		"escape":     {replace(`"mods/balm`, `"../balm`), model.CodeUnsafePath},
		"own folder": {replace(`"mods/balm`, `".PackDex/balm`), model.CodeUnsafePath},
		"userinfo":   {replace(`https://github.com`, `https://a:b@github.com`), model.CodeStateInvalid},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := ParseState([]byte(tc.data))
			wantCode(t, err, tc.code)
		})
	}
}

func TestStripCredentials(t *testing.T) {
	for in, want := range map[string]string{ //nolint:gosec // fake credentials to prove they are stripped
		"https://tok@github.com/a/b.git":    "https://github.com/a/b.git",
		"https://u:p@host/a?x=1#f":          "https://host/a",
		"ssh://git@host/a":                  "ssh://git@host/a",
		"ssh://git:pw@host/a":               "ssh://git@host/a",
		"git@github.com:a/b.git":            "git@github.com:a/b.git",
		"/srv/packs/my pack":                "/srv/packs/my pack",
		"https://u:p%zz@host/a":             "https://host/a",
		"file:///srv/repo.git":              "file:///srv/repo.git",
		"http://user@host:8080/path/r.git/": "http://host:8080/path/r.git/",
	} {
		if got := StripCredentials(in); got != want {
			t.Errorf("StripCredentials(%q) = %q, want %q", in, got, want)
		}
	}
}
