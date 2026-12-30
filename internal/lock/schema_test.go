package lock

import (
	"strings"
	"testing"

	"github.com/dlclark/regexp2"
	"github.com/santhosh-tekuri/jsonschema/v6"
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
	s, err := c.Compile("../../spec/schemas/lock.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func schemaAccepts(t *testing.T, s *jsonschema.Schema, doc string) bool {
	t.Helper()
	instance, err := jsonschema.UnmarshalJSON(strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	return s.Validate(instance) == nil
}

var (
	hash1   = strings.Repeat("ab", 20)
	hash512 = strings.Repeat("cd", 64)

	modrinthRecord = `"modrinth":{"project_id":"AABBCCDD","version_id":"EEFFGGHH","filename":"a.jar","size":1,"sha1":"` + hash1 +
		`","sha512":"` + hash512 + `","url":"https://cdn.modrinth.com/a.jar"}`
	curseRecord = `"curseforge":{"project_id":1,"file_id":2,"filename":"a.jar","size":1}`
)

const (
	head = `{"lock_version":3,"minecraft":"1.21.1","loader":{"name":"neoforge","version":"21.1.1"},"entries":{`
	base = `"type":"mod","name":"A","version":"1","side":"both","dependencies":[]`
)

func one(entry string) string { return head + `"a":{` + entry + `}}}` }

func record(source, body string) string {
	return one(base + `,"source":"` + source + `","pairing":"none","files":{"` + source + `":{` + body + `}}`)
}

func TestSchemaAgreement(t *testing.T) {
	schema := compileSchema(t)
	mr := base + `,"source":"modrinth","pairing":"pending","files":{` + modrinthRecord + `}`
	gh := `"repo":"a/b","tag":"v1","filename":"a.jar","size":1,"sha512":"` + hash512 + `","url":"https://github.com/a/b/a.jar"`
	direct := `"url":"https://example.com/a.jar","filename":"a.jar","size":1,"sha512":"` + hash512 + `"`
	local := `"path":"jars/a.jar","filename":"a.jar","size":1,"sha512":"` + hash512 + `"`
	swap := func(from, to string) string {
		if !strings.Contains(one(mr), from) {
			t.Fatalf("%q is not in the base document", from)
		}
		return strings.Replace(one(mr), from, to, 1)
	}
	with := func(extra string) string { return one(mr + "," + extra) }
	valid := []string{
		head + `}}`,
		one(mr),
		with(`"request":{}`),
		with(`"request":{"source":"modrinth","modrinth":"abc","curseforge":5,"pin":"1","channel":"alpha","ignore_dependencies":["b"]}`),
		with(`"request":{"curseforge":"slug","repo":"a/b","asset":"*","url":"https://e.com/x","sha512":"` + hash512 + `","path":"jars/x.jar","tag":"v"}`),
		with(`"minecraft":"1.21"`),
		with(`"moddex_id":1,"license":"MIT","mods":{"a":"1","B.c":""},"nested_mods":{}`),
		with(`"requirements":{"neoforge":[{"range":"[21.1.65,)"}]}`),
		with(`"requirements":{"Create":[{"range":"[6,)","side":"client"},{}],"forge":[{"side":"server"}]}`),
		one(base + `,"source":"curseforge","pairing":"size","files":{` + modrinthRecord + `,` + curseRecord + `}`),
		record("curseforge", `"project_id":1,"file_id":2,"filename":"a.jar","size":1,"sha1":"`+hash1+`","fingerprint":0,"distribution":false`),
		record("github", gh),
		record("url", direct),
		record("local", local),
	}
	invalid := []string{
		swap(`"lock_version":3,`, ``),
		swap(`"minecraft":"1.21.1",`, ``),
		swap(`"minecraft":"1.21.1"`, `"minecraft":"latest"`),
		swap(`"name":"neoforge"`, `"name":"forge"`),
		swap(`"version":"21.1.1"`, `"version":""`),
		`{"lock_version":3,"minecraft":"1.21.1","loader":{"name":"neoforge","version":"1"}}`,
		swap(`"a":{`, `"A":{`),
		swap(`"type":"mod",`, ``),
		swap(`"type":"mod"`, `"Type":"mod"`),
		swap(`"type":"mod"`, `"type":"world"`),
		swap(`"name":"A"`, `"name":""`),
		swap(`"name":"A"`, `"name":null`),
		swap(`"version":"1",`, ``),
		swap(`"side":"both"`, `"side":"up"`),
		swap(`,"dependencies":[]`, ``),
		swap(`"dependencies":[]`, `"dependencies":["b","b"]`),
		swap(`"dependencies":[]`, `"dependencies":["B"]`),
		swap(`"pairing":"pending"`, `"pairing":"guess"`),
		swap(`"pairing":"pending"`, `"pairing":"size"`),
		swap(`"source":"modrinth"`, `"source":"curseforge"`),
		swap(`"source":"modrinth"`, `"source":"ftp"`),
		swap(`"files":{`+modrinthRecord+`}`, `"files":{}`),
		swap(`"files":{`, `"files":{`+curseRecord+`,`),
		swap(`"AABBCCDD"`, `"short"`),
		swap(`"size":1`, `"size":0`),
		swap(`"size":1`, `"size":"1"`),
		swap(hash1, "abc"),
		swap(`https://cdn.modrinth.com/`, `https://evil.example/`),
		swap(`"filename":"a.jar"`, `"filename":"../a.jar"`),
		swap(`"filename":"a.jar",`, ``),
		with(`"extra":1`),
		with(`"minecraft":""`),
		with(`"minecraft":"latest"`),
		with(`"moddex_id":0`),
		with(`"license":""`),
		with(`"mod_ids":["a"]`),
		with(`"mods":{"a b":"1"}`),
		with(`"mods":{"a":1}`),
		with(`"nested_mods":["a"]`),
		with(`"request":{"side":"both"}`),
		with(`"requirements":{"so dium":[{}]}`),
		with(`"requirements":{"neoforge":[]}`),
		with(`"requirements":{"neoforge":["[1,)"]}`),
		with(`"requirements":{"neoforge":[{"range":""}]}`),
		with(`"requirements":{"neoforge":[{"side":"both"}]}`),
		with(`"requirements":{"neoforge":[{"Range":"[1,)"}]}`),
		with(`"requirements":{"neoforge":[{},{}]}`),
		with(`"request":{"pin":""}`),
		with(`"request":{"curseforge":0}`),
		with(`"request":{"url":"http://e.com"}`),
		with(`"request":{"path":"x/a.jar"}`),
		record("curseforge", `"project_id":"1","file_id":2,"filename":"a.jar","size":1`),
		record("curseforge", `"project_id":1,"file_id":0,"filename":"a.jar","size":1`),
		record("curseforge", `"project_id":1,"file_id":2,"filename":"a.jar","size":1,"sha1":""`),
		record("curseforge", `"project_id":1,"file_id":2,"filename":"a.jar","size":1,"fingerprint":4294967296`),
		record("curseforge", `"project_id":1,"file_id":2,"filename":"a.jar","size":1,"url":"https://e.com"`),
		record("github", strings.Replace(gh, "https://github.com/", "https://e.com/", 1)),
		record("github", strings.Replace(gh, `"tag":"v1"`, `"tag":""`, 1)),
		record("url", strings.Replace(direct, "https:", "http:", 1)),
		record("local", strings.Replace(local, "jars/", "mods/", 1)),
		swap(`"pairing":"pending"`, `"pairing":"none"`) + "x",
	}
	for _, doc := range valid {
		if !schemaAccepts(t, schema, doc) {
			t.Errorf("schema rejects valid: %s", doc)
		}
		l, err := Parse([]byte(doc))
		if err != nil {
			t.Errorf("Parse rejects valid: %v\n%s", err, doc)
			continue
		}
		encoded, err := Encode(l)
		if err != nil || !schemaAccepts(t, schema, string(encoded)) {
			t.Errorf("encoding is not accepted by the schema: %v\n%s", err, encoded)
		}
	}
	for i, doc := range invalid {
		// The last case is broken JSON, which the schema library cannot load.
		if i < len(invalid)-1 && schemaAccepts(t, schema, doc) {
			t.Errorf("schema accepts invalid: %s", doc)
		}
		if _, err := Parse([]byte(doc)); err == nil {
			t.Errorf("Parse accepts invalid: %s", doc)
		}
	}
}
