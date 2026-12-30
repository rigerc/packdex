package lock

import (
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func TestVersion1(t *testing.T) {
	v1 := func(extra string) string {
		doc := one(base + `,"source":"modrinth","pairing":"pending","request":{},"files":{` + modrinthRecord + `}` + extra)
		return strings.Replace(doc, `"lock_version":3`, `"lock_version":1`, 1)
	}
	l, err := Parse([]byte(v1(`,"mod_ids":["a","b"],"requirements":{"neoforge":["[21.1,)","[21,)"]}`)))
	if err != nil {
		t.Fatal(err)
	}
	e := l.Entries["a"]
	if !maps.Equal(e.Mods, map[string]string{"a": "", "b": ""}) || e.NestedMods != nil {
		t.Fatalf("mods = %v, nested = %v", e.Mods, e.NestedMods)
	}
	want := map[string][]model.Requirement{"neoforge": {{Range: "[21.1,)", Side: model.SideBoth}, {Range: "[21,)", Side: model.SideBoth}}}
	if !reflect.DeepEqual(e.Requirements, want) {
		t.Fatalf("requirements = %v", e.Requirements)
	}
	out, err := Encode(l)
	if err != nil || !strings.Contains(string(out), `"lock_version": 3`) || strings.Contains(string(out), "nested_mods") {
		t.Fatalf("%v\n%s", err, out)
	}
	if again, err := Parse(out); err != nil || !reflect.DeepEqual(again, l) {
		t.Fatalf("not stable: %v", err)
	}
	for _, bad := range []string{
		`,"mods":{}`, `,"minecraft":"1.21"`, `,"nested_mods":{}`, `,"mod_ids":["a","a"]`, `,"mod_ids":[1]`, `,"mod_ids":[""]`,
		`,"requirements":{"neoforge":[""]}`, `,"requirements":{"neoforge":[]}`, `,"requirements":{"neoforge":[{}]}`, `,"extra":1`,
	} {
		if _, err := Parse([]byte(v1(bad))); model.CodeOf(err) != model.CodeLockInvalid {
			t.Errorf("%s: %v", bad, err)
		}
	}
	for _, bad := range []string{`{"lock_version":0}`, `{"lock_version":1.5}`, `{"lock_version":1,"entries":[]}`} {
		if _, err := Parse([]byte(bad)); model.CodeOf(err) != model.CodeLockInvalid {
			t.Errorf("%s: %v", bad, err)
		}
	}
}

func TestVersion2(t *testing.T) {
	v2 := func(extra string) []byte {
		doc := one(base + `,"source":"modrinth","pairing":"pending","request":{},"mods":{"a":"1"},"nested_mods":{},"files":{` + modrinthRecord + `}` + extra)
		return []byte(strings.Replace(doc, `"lock_version":3`, `"lock_version":2`, 1))
	}
	l, err := Parse(v2(""))
	if err != nil || l.Entries["a"].Mods["a"] != "1" || l.Entries["a"].NestedMods == nil || l.Entries["a"].Minecraft != "" {
		t.Fatalf("%+v, %v", l, err)
	}
	if out, err := Encode(l); err != nil || !strings.Contains(string(out), `"lock_version": 3`) {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, bad := range [][]byte{v2(`,"minecraft":"1.21"`), v2(`,"mod_ids":["a"]`), []byte(`{"lock_version":2,"entries":[]}`)} {
		if _, err := Parse(bad); model.CodeOf(err) != model.CodeLockInvalid {
			t.Errorf("%s: %v", bad, err)
		}
	}
}
