package install

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dlclark/regexp2"
	"github.com/pelletier/go-toml/v2"
	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/rigerc/packdex/internal/model"
)

func compileLocalSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	compiler := jsonschema.NewCompiler()
	compiler.UseRegexpEngine(func(s string) (jsonschema.Regexp, error) {
		re, err := regexp2.Compile(s, regexp2.ECMAScript)
		return ecma{re}, err
	})
	schema, err := compiler.Compile("../../spec/schemas/local.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func localSchemaAccepts(t *testing.T, schema *jsonschema.Schema, doc string) bool {
	t.Helper()
	var value map[string]any
	if err := toml.Unmarshal([]byte(doc), &value); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return schema.Validate(instance) == nil
}

func TestLocalLauncher(t *testing.T) {
	dir := t.TempDir()
	want := Local{
		Format: 1, Client: rooted("/games/client"), Server: rooted("/games/server"),
		Launcher: &Launcher{Name: "prism", Instance: "pack-one", Managed: true},
	}
	if err := WriteLocal(dir, want); err != nil {
		t.Fatal(err)
	}
	got, err := ReadLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Client != want.Client || got.Server != want.Server || got.Launcher == nil || *got.Launcher != *want.Launcher {
		t.Fatalf("got %+v", got)
	}
	data, err := os.ReadFile(filepath.Join(dir, ".packdex", "local.toml")) // #nosec G304 -- a test file
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "[launcher]") || !strings.Contains(string(data), "managed = true") {
		t.Fatalf("local.toml:\n%s", data)
	}

	// Unmanaged is the default and may be left out or written as false.
	unmanaged := Local{Format: 1, Launcher: &Launcher{Name: "prism", Instance: "plain"}}
	if err := WriteLocal(dir, unmanaged); err != nil {
		t.Fatal(err)
	}
	got, err = ReadLocal(dir)
	if err != nil || got.Launcher == nil || got.Launcher.Managed || got.Launcher.Instance != "plain" {
		t.Fatalf("unmanaged: %+v %v", got, err)
	}
	for _, name := range []string{"prism", "pandora", "cmd-launcher"} {
		l := Local{Format: 1, Launcher: &Launcher{Name: name, Instance: "inst"}}
		if err := WriteLocal(dir, l); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}

	// Both the Go reader and the schema refuse bad launcher tables.
	for content, code := range map[string]model.Code{
		"format = 1\n[launcher]\nname = \"other\"\ninstance = \"x\"\n":            model.CodeManifestInvalid,
		"format = 1\n[launcher]\nname = \"prism\"\n":                              model.CodeManifestInvalid,
		"format = 1\n[launcher]\ninstance = \"x\"\n":                              model.CodeManifestInvalid,
		"format = 1\n[launcher]\nname = \"prism\"\ninstance = \"a/b\"\n":          model.CodeManifestInvalid,
		"format = 1\n[launcher]\nname = \"prism\"\ninstance = \"x\"\nextra = 1\n": model.CodeManifestInvalid,
		"format = 1\nlauncher = \"prism\"\n":                                      model.CodeManifestInvalid,
	} {
		put(t, dir, map[string]string{".packdex/local.toml": content})
		_, err := ReadLocal(dir)
		wantCode(t, err, code)
	}
	if err := WriteLocal(dir, Local{Launcher: &Launcher{Name: "other", Instance: "x"}}); model.CodeOf(err) != model.CodeManifestInvalid {
		t.Errorf("WriteLocal unknown launcher: %v", err)
	}
	if err := WriteLocal(dir, Local{Launcher: &Launcher{Name: "prism", Instance: "a/b"}}); model.CodeOf(err) != model.CodeManifestInvalid {
		t.Errorf("WriteLocal unsafe instance: %v", err)
	}

	schema := compileLocalSchema(t)
	valid := []string{
		"format = 1\n",
		"format = 1\nclient = \"/c\"\n",
		"format = 1\n[launcher]\nname = \"prism\"\ninstance = \"x\"\n",
		"format = 1\n[launcher]\nname = \"pandora\"\ninstance = \"x\"\nmanaged = true\n",
		"format = 1\n[launcher]\nname = \"cmd-launcher\"\ninstance = \"x\"\nmanaged = false\n",
		"format = 1\n[launcher]\nname = \"prism\"\ninstance = \"x\"\nmanaged = true\nestimated = true\n[launcher.java]\nmemory = \"3584M\"\n",
	}
	for _, doc := range valid {
		if !localSchemaAccepts(t, schema, doc) {
			t.Errorf("schema rejects valid:\n%s", doc)
		}
	}
	invalid := []string{
		"client = \"/c\"\n",
		"format = 2\n",
		"format = 1\nextra = 1\n",
		"format = 1\nclient = 2\n",
		"format = 1\n[launcher]\nname = \"other\"\ninstance = \"x\"\n",
		"format = 1\n[launcher]\nname = \"prism\"\n",
		"format = 1\n[launcher]\ninstance = \"x\"\n",
		"format = 1\n[launcher]\nname = \"prism\"\ninstance = \"\"\n",
		"format = 1\n[launcher]\nname = \"prism\"\ninstance = \"x\"\nextra = 1\n",
		"format = 1\nlauncher = \"prism\"\n",
	}
	for _, doc := range invalid {
		if localSchemaAccepts(t, schema, doc) {
			t.Errorf("schema accepts invalid:\n%s", doc)
		}
	}
}
