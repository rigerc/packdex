package userconfig

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/dlclark/regexp2"
	"github.com/pelletier/go-toml/v2"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

type ecmaRegexp struct{ re *regexp2.Regexp }

func (e ecmaRegexp) MatchString(s string) bool {
	ok, err := e.re.MatchString(s)
	return err == nil && ok
}
func (e ecmaRegexp) String() string { return e.re.String() }

func TestConfigSchemaAgreement(t *testing.T) {
	compiler := jsonschema.NewCompiler()
	compiler.UseRegexpEngine(func(s string) (jsonschema.Regexp, error) {
		re, err := regexp2.Compile(s, regexp2.ECMAScript)
		return ecmaRegexp{re}, err
	})
	schema, err := compiler.Compile("../../spec/schemas/config.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	accepts := func(doc string) bool {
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
	valid := []string{
		"format = 1\n",
		"format = 1\n[credentials]\ngithub_token = 'x'\n",
		"format = 1\n[credentials]\nmodrinth_token = 'x'\n",
		"format = 1\n[launchers.prism]\ncommand = ['flatpak', 'run', 'org.prismlauncher.PrismLauncher']\n",
		"format = 1\n[launchers.prism]\ndir = '" + rooted("/data/prism") + "'\n",
		"format = 1\n[launchers.pandora]\n",
		"format = 1\n[launchers.cmd-launcher]\ncommand = ['cmd-launcher']\ndir = '" + rooted("/mc") + "'\n",
	}
	for _, doc := range valid {
		if !accepts(doc) {
			t.Errorf("schema rejects valid:\n%s", doc)
		}
		if _, err := Load(write1(t, doc), noEnv); err != nil {
			t.Errorf("Load rejects valid: %v\n%s", err, doc)
		}
	}
	invalid := []string{
		"",
		"format = 2\n",
		"format = 1\nextra = 1\n",
		"format = 1\n[launchers.other]\ndir = '/x'\n",
		"format = 1\n[launchers.prism]\nextra = 1\n",
		"format = 1\n[launchers.prism]\ncommand = 'prismlauncher'\n",
		"format = 1\n[launchers.prism]\ncommand = ['']\n",
		"format = 1\n[launchers.prism]\ndir = 1\n",
		"format = 1\nlaunchers = 'prism'\n",
	}
	for _, doc := range invalid {
		if accepts(doc) {
			t.Errorf("schema accepts invalid:\n%s", doc)
		}
		if _, err := Load(write1(t, doc), noEnv); err == nil {
			t.Errorf("Load accepts invalid:\n%s", doc)
		}
	}
}
