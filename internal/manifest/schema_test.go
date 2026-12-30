package manifest

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/dlclark/regexp2"
	"github.com/pelletier/go-toml/v2"
	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/rigerc/packdex/internal/model"
)

type ecmaRegexp struct{ re *regexp2.Regexp }

func (e ecmaRegexp) MatchString(s string) bool {
	ok, err := e.re.MatchString(s)
	return err == nil && ok
}

func (e ecmaRegexp) String() string { return e.re.String() }

func compileSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	c := jsonschema.NewCompiler()
	c.UseRegexpEngine(func(s string) (jsonschema.Regexp, error) {
		re, err := regexp2.Compile(s, regexp2.ECMAScript)
		return ecmaRegexp{re}, err
	})
	s, err := c.Compile("../../spec/schemas/manifest.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func schemaAccepts(t *testing.T, s *jsonschema.Schema, doc string) bool {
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
	return s.Validate(instance) == nil
}

const header = `format = 1
name = "P"
version = "1"
minecraft = "1.21.1"
[loader]
name = "neoforge"
version = "21.1.1"
`

var hash512 = strings.Repeat("ab", 64)

func TestSchemaAgreement(t *testing.T) {
	schema := compileSchema(t)
	mod := func(body string) string { return header + "[mods]\nx = " + body + "\n" }
	replace := func(from, to string) string { return strings.Replace(header, from, to, 1) }
	two := func(line string) string { return strings.Replace(header, "format = 1\n", "format = 2\n"+line, 1) }
	three := func(body string) string { return strings.Replace(header, "format = 1\n", "format = 3\n", 1) + body }
	client := func(body string) string { return three("[java.client]\n" + body + "\n") }
	valid := []string{
		header,
		three(""),
		three("[java]\n"),
		client(""),
		client("memory = \"10G\"\nmin_memory = \"512m\"\nflags = [\"-XX:+UseZGC\", \"-XX:-A\", \"-XX:ReservedCodeCacheSize=512m\"]"),
		client("flags = []\n[java.server]\nmemory = \"8g\""),
		"java = { client = { memory = \"1G\" } }\n" + three(""),
		"accept_minecraft = [\"1.21\"]\n" + three("[java.server]\nmin_memory = \"1G\"\n"),
		two(""),
		two("accept_minecraft = [\"1.21\", \"1.20\"]\n"),
		"server_mods_on_client = true\n" + header,
		"server_mods_on_client = false\n" + header,
		"summary = \"s\"\nauthors = [\"a\"]\nlicense = \"MIT\"\ntargets = [\"modrinth\"]\n" + header,
		header + "[sources]\nprefer = [\"curseforge\", \"modrinth\"]\n",
		header + "[sources]\n[mods]\n[resourcepacks]\nr = {}\n[shaders.s]\noptional = true\ndefault = false\n",
		mod(`{}`),
		mod(`{ source = "modrinth", modrinth = "AABBCCDD", curseforge = 12, pin = "1.0", channel = "beta" }`),
		mod(`{ curseforge = "slug", side = "server", redistribute = false }`),
		mod(`{ source = "curseforge", pin = "1234" }`),
		mod(`{ pin = "1.0" }`),
		mod(`{ source = "github", repo = "a-b/c.d_e", tag = "v1", asset = "*.jar" }`),
		mod(`{ source = "url", url = "https://example.com/a.jar", sha512 = "` + hash512 + `" }`),
		mod(`{ source = "local", path = "jars/a.jar", ignore_dependencies = ["a", "b"] }`),
		mod(`{ optional = false }`),
		header + "[mods]\nx.pin = \"1\"\n",
	}
	invalid := []string{
		header + "[java]\n",
		header + "[java.client]\nmemory = \"1G\"\n",
		two("") + "[java.client]\nmemory = \"1G\"\n",
		replace("format = 1", "format = 4"),
		three("[java.both]\n"),
		three("[java]\nclient = 1\n"),
		three("[java]\nmemory = \"1G\"\n"),
		client("Memory = \"1G\""),
		client("extra = 1"),
		client("memory = 1024"),
		client("memory = \"\""),
		client("memory = \"0G\""),
		client("memory = \"10\""),
		client("memory = \"1.5G\""),
		client("memory = \"99999999G\""),
		client("min_memory = \"1T\""),
		client("flags = \"-XX:+UseZGC\""),
		client("flags = [1]"),
		client("flags = [\"\"]"),
		client("flags = [\"-javaagent:x.jar\"]"),
		client("flags = [\"-XX:OnError=touch x\"]"),
		client("flags = [\"-XX:+UseZGC\\n\"]"),
		client("flags = [\"-Xmx4G\"]"), replace("format = 1\n", ""),
		replace("format = 1", "format = 0"),
		"accept_minecraft = [\"1.21\"]\n" + header,
		"server_mods_on_client = \"yes\"\n" + header,
		two("accept_minecraft = []\n"),
		two("accept_minecraft = \"1.21\"\n"),
		two("accept_minecraft = [\"1.21.x\"]\n"),
		two("accept_minecraft = [\"1.21\", \"1.21\"]\n"),
		replace("format = 1", `format = "1"`),
		replace(`name = "P"`, `name = ""`),
		replace(`name = "P"`, `name = "`+strings.Repeat("n", 101)+`"`),
		replace(`name = "P"`, `Name = "P"`),
		replace(`version = "1"`, "version = 1"),
		replace(`minecraft = "1.21.1"`, `minecraft = "1.21.x"`),
		replace(`name = "neoforge"`, `name = "fabric"`),
		replace(`version = "21.1.1"`, `version = ""`),
		replace("[loader]", "[loader]\nextra = 1"),
		"extra = 1\n" + header,
		"authors = [\"\"]\n" + header,
		"targets = []\n" + header,
		"targets = [\"github\"]\n" + header,
		"targets = [\"modrinth\", \"modrinth\"]\n" + header,
		header + "[sources]\nprefer = []\n",
		header + "[sources]\nother = 1\n",
		header + "[extra]\n",
		header + "[mods]\nBad = {}\n",
		header + "[mods]\n\"a.b\" = {}\n",
		header + "[[mods.x]]\n",
		mod(`1`),
		mod(`{ Pin = "1" }`),
		mod(`{ unknown = 1 }`),
		mod(`{ source = "ftp" }`),
		mod(`{ modrinth = "ab" }`),
		mod(`{ modrinth = "a b c" }`),
		mod(`{ modrinth = "" }`),
		mod(`{ curseforge = 0 }`),
		mod(`{ curseforge = "" }`),
		mod(`{ curseforge = true }`),
		mod(`{ source = "github" }`),
		mod(`{ source = "github", repo = "nope" }`),
		mod(`{ repo = "a/b" }`),
		mod(`{ source = "modrinth", tag = "v1" }`),
		mod(`{ asset = "x" }`),
		mod(`{ source = "github", repo = "a/b", tag = "" }`),
		mod(`{ source = "github", repo = "a/b", tag = "v", pin = "v" }`),
		mod(`{ source = "github", repo = "a/b", pin = "v" }`),
		mod(`{ source = "url", url = "https://e.com/a.jar", sha512 = "` + hash512 + `", pin = "1" }`),
		mod(`{ source = "local", path = "jars/a.jar", pin = "1" }`),
		mod(`{ source = "url", url = "https://e.com/a" }`),
		mod(`{ source = "url", sha512 = "` + hash512 + `" }`),
		mod(`{ url = "https://e.com/a" }`),
		mod(`{ source = "url", url = "http://e.com/a", sha512 = "` + hash512 + `" }`),
		mod(`{ sha512 = "ABC" }`),
		mod(`{ source = "local" }`),
		mod(`{ path = "jars/a.jar" }`),
		mod(`{ source = "local", path = "other/a.jar" }`),
		mod(`{ source = "local", path = "jars/../a.jar" }`),
		mod(`{ pin = "" }`),
		mod(`{ channel = "nightly" }`),
		mod(`{ ignore_dependencies = ["A"] }`),
		mod(`{ ignore_dependencies = ["a", "a"] }`),
		mod(`{ side = "" }`),
		mod(`{ optional = "yes" }`),
		mod(`{ default = true }`),
		mod(`{ optional = false, default = false }`),
	}
	for _, doc := range valid {
		if !schemaAccepts(t, schema, doc) {
			t.Errorf("schema rejects valid:\n%s", doc)
		}
		if _, err := Parse([]byte(doc)); err != nil {
			t.Errorf("Parse rejects valid: %v\n%s", err, doc)
		}
	}
	for _, doc := range invalid {
		if schemaAccepts(t, schema, doc) {
			t.Errorf("schema accepts invalid:\n%s", doc)
		}
		if _, err := Parse([]byte(doc)); err == nil {
			t.Errorf("Parse accepts invalid:\n%s", doc)
		}
	}
}

func TestSchemaAcceptsExample(t *testing.T) {
	data, err := os.ReadFile("../../spec/examples/my-pack/packdex.toml")
	if err != nil {
		t.Fatal(err)
	}
	if !schemaAccepts(t, compileSchema(t), string(data)) {
		t.Error("schema rejects the example")
	}
}

func TestPinErrorNamesTheWayOut(t *testing.T) {
	for body, want := range map[string]string{
		`{ source = "github", repo = "a/b", pin = "v" }`:   "use tag",
		`{ source = "local", path = "jars/a", pin = "1" }`: "remove it",
	} {
		_, err := Parse([]byte(header + "[mods]\nx = " + body + "\n"))
		if model.CodeOf(err) != model.CodeManifestInvalid || !strings.Contains(err.Error(), "mods.x.pin") ||
			!strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", body, err)
		}
	}
}
