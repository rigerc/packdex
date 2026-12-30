package lock

import (
	"bytes"
	"io/fs"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
)

func read(t *testing.T, name string) []byte {
	t.Helper()
	data, err := fs.ReadFile(os.DirFS("../../spec/examples/my-pack"), name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestExampleRoundTrip(t *testing.T) {
	data := read(t, Filename)
	l, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	out, err := Encode(l)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, data) {
		t.Errorf("round trip differs:\n%s", out)
	}
	m, err := manifest.Parse(read(t, manifest.Filename))
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(l, m); err != nil {
		t.Error(err)
	}
	if s := Compare(l, m); s.Stale() {
		t.Errorf("stale: %+v", s)
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name, doc string
		code      model.Code
	}{
		{"newer", `{"lock_version":4,"new":true}`, model.CodeFormatTooNew},
		{"not json", `{`, model.CodeLockInvalid},
		{"duplicate key", head + `"a":{},"a":{}}}`, model.CodeLockInvalid},
		{"two documents", head + `}}{}`, model.CodeLockInvalid},
		{"utf-8", "{\"\xff\":1}", model.CodeLockInvalid},
		{"unsafe filename", record("url", `"url":"https://e.com/a","filename":"con.jar","size":1,"sha512":"`+hash512+`"`), model.CodeUnsafePath},
		{"unsafe request path", one(base + `,"source":"modrinth","pairing":"none","request":{"path":"jars/nul"},"files":{` + modrinthRecord + `}`), model.CodeUnsafePath},
	}
	for _, tt := range tests {
		if _, err := Parse([]byte(tt.doc)); model.CodeOf(err) != tt.code {
			t.Errorf("%s: %v", tt.name, err)
		}
	}
}

func mod(filename string, deps ...string) Entry {
	return Entry{
		Type: model.TypeMod, Name: "N", Version: "1", Side: model.SideBoth, Source: model.URL,
		Request: &manifest.Request{}, Dependencies: deps, ModDexID: 0, License: "",
		Pairing: model.PairNone,
		Files: map[model.Source]model.FileRef{model.URL: {
			Source: model.URL, Filename: filename, Size: 1, URL: "https://e.com/a",
			Hashes: model.Hashes{SHA1: "", SHA512: strings.Repeat("a", 128), Fingerprint: 0},
		}},
	}
}

func pack(entries map[string]Entry) *Lock {
	return &Lock{Minecraft: "1.21.1", Loader: model.Loader{Name: "neoforge", Version: "21.1.200"}, Entries: entries}
}

func requiring(id, rng string) Entry {
	e := mod("a.jar")
	e.Requirements = map[string][]model.Requirement{id: {{Range: rng, Side: model.SideBoth}}}
	return e
}

func dependency(e Entry) Entry {
	e.Request = nil
	return e
}

func modIDs(e Entry, side model.Side, ids ...string) Entry {
	e.Mods, e.Side = map[string]string{}, side
	for _, id := range ids {
		e.Mods[id] = "1"
	}
	return e
}

func TestValidate(t *testing.T) {
	off := false
	sided := &manifest.Manifest{Mods: map[string]manifest.Entry{"a": {Side: model.SideClient}, "b": {Side: model.SideServer}}}
	disabled := &manifest.Manifest{Mods: map[string]manifest.Entry{"b": {Optional: true, Default: &off}}}
	clash := map[string]Entry{"a": modIDs(mod("a.jar"), model.SideBoth, "x"), "b": modIDs(mod("b.jar"), model.SideBoth, "x")}
	curse := mod("c.jar")
	curse.Source = model.CurseForge
	curse.Files = map[model.Source]model.FileRef{model.CurseForge: {ProjectID: "1", FileID: "2", Filename: "c.jar", Size: 1}}
	wrongSource := mod("a.jar")
	wrongSource.Files[model.URL] = model.FileRef{Source: model.Local, Filename: "a.jar", Size: 1}
	tests := []struct {
		name    string
		entries map[string]Entry
		m       *manifest.Manifest
		want    string
	}{
		{"ok with cycle", map[string]Entry{"a": mod("a.jar", "b"), "b": dependency(mod("b.jar", "a"))}, nil, ""},
		{"missing dependency", map[string]Entry{"a": mod("a.jar", "b")}, nil, "not in the lock"},
		{"orphan", map[string]Entry{"a": dependency(mod("a.jar"))}, nil, "not requested"},
		{"orphan cycle", map[string]Entry{"a": dependency(mod("a.jar", "b")), "b": dependency(mod("b.jar", "a"))}, nil, "not requested"},
		{"same path", map[string]Entry{"a": mod("X.jar"), "b": mod("x.JAR")}, nil, "both install"},
		{"same mod id", clash, nil, "both contain"},
		{"split sides", clash, sided, ""},
		{"disabled", clash, disabled, ""},
		{"split detected sides", map[string]Entry{"a": modIDs(mod("a.jar"), model.SideClient, "x"), "b": modIDs(mod("a.jar"), model.SideServer, "x")}, nil, ""},
		{"curseforge needs sha512", map[string]Entry{"c": curse}, nil, "sha512"},
		{"record source", map[string]Entry{"a": wrongSource}, nil, "record says"},
		{"requirements are fine", map[string]Entry{"a": requiring("neoforge", "[21.1.65,)")}, nil, ""},
		{"unknown requirement", map[string]Entry{"a": requiring("so dium", "[1,)")}, nil, "mod id"},
		{"requirement on a mod", map[string]Entry{"a": requiring("sodium", "")}, nil, ""},
		{"bad range", map[string]Entry{"a": requiring("sodium", "\n")}, nil, "printable"},
	}
	for _, tt := range tests {
		err := Validate(pack(tt.entries), tt.m)
		switch {
		case tt.want == "" && err != nil:
			t.Errorf("%s: %v", tt.name, err)
		case tt.want != "" && (model.CodeOf(err) != model.CodeLockInvalid || !strings.Contains(err.Error(), tt.want)):
			t.Errorf("%s: %v", tt.name, err)
		}
	}
}

func TestEncode(t *testing.T) {
	e := mod("a<&>.jar", "z", "b")
	e.Request = &manifest.Request{CurseForge: "slug", Pin: "<1>"}
	out, err := Encode(pack(map[string]Entry{"a": e}))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"a<&>.jar"`, `"curseforge": "slug"`, `"pin": "<1>"`, "\"b\",\n        \"z\""} {
		if !strings.Contains(string(out), want) {
			t.Errorf("missing %s in\n%s", want, out)
		}
	}
	if !reflect.DeepEqual(e.Dependencies, []string{"z", "b"}) {
		t.Error("Encode reordered the caller's slice")
	}
	empty, err := Encode(pack(nil))
	if err != nil || !strings.Contains(string(empty), `"entries": {}`) || !bytes.HasSuffix(empty, []byte("}\n")) {
		t.Errorf("empty: %v %s", err, empty)
	}
	bad := mod("a.jar")
	bad.Files = map[model.Source]model.FileRef{model.CurseForge: {ProjectID: "x", FileID: "1"}}
	if _, err := Encode(pack(map[string]Entry{"a": bad})); model.CodeOf(err) != model.CodeLockInvalid {
		t.Errorf("non-integer id: %v", err)
	}
}

func TestRequirementsRoundTrip(t *testing.T) {
	e := requiring("neoforge", "[21.1.65,)")
	e.Requirements["minecraft"] = []model.Requirement{{Range: "[1.21,1.22)", Side: model.SideBoth}, {Range: "[1.20,)", Side: model.SideClient}}
	e.Requirements["Mixed.Case"] = []model.Requirement{{Range: "", Side: model.SideBoth}}
	e.Mods, e.NestedMods = map[string]string{"Own": "1", "vague": ""}, map[string]string{}
	data, err := Encode(pack(map[string]Entry{"a": e}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"requirements"`) {
		t.Fatalf("requirements not written:\n%s", data)
	}
	l, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	got := l.Entries["a"].Requirements
	if back := l.Entries["a"]; !reflect.DeepEqual(back.Mods, e.Mods) || back.NestedMods == nil || len(back.NestedMods) != 0 {
		t.Fatalf("mods = %v, nested = %v", back.Mods, back.NestedMods)
	}
	if !reflect.DeepEqual(got, e.Requirements) {
		t.Fatalf("round trip = %+v, want %+v", got, e.Requirements)
	}
	// Absent requirements stay absent.
	plain, err := Encode(pack(map[string]Entry{"a": mod("a.jar")}))
	if err != nil || strings.Contains(string(plain), "requirements") || strings.Contains(string(plain), "mods") {
		t.Fatalf("plain: %v %s", err, plain)
	}
}

func TestCompare(t *testing.T) {
	pinned := mod("c.jar")
	pinned.Request = &manifest.Request{Pin: "1"}
	l := pack(map[string]Entry{"a": mod("a.jar"), "b": dependency(mod("b.jar")), "c": pinned, "d": mod("d.jar")})
	m := &manifest.Manifest{
		Minecraft: "1.21.1", Loader: l.Loader,
		Mods:    map[string]manifest.Entry{"b": {}, "c": {}, "e": {}},
		Shaders: map[string]manifest.Entry{"a": {}},
	}
	got := Compare(l, m)
	want := Staleness{Pack: false, Added: []string{"b", "e"}, Removed: []string{"d"}, Changed: []string{"a", "c"}}
	if !reflect.DeepEqual(got, want) || !got.Stale() {
		t.Errorf("got %+v", got)
	}

	// Files for a version that is not accepted any more, dependencies included.
	a, b := mod("a.jar", "b"), dependency(mod("b.jar"))
	a.Minecraft, b.Minecraft = "1.21", "1.21"
	l = pack(map[string]Entry{"a": a, "b": b})
	m.Mods, m.Shaders, m.AcceptMinecraft = map[string]manifest.Entry{"a": {}}, nil, []string{"1.21", "1.20"}
	if s := Compare(l, m); s.Stale() {
		t.Errorf("accepted version: %+v", s)
	}
	m.AcceptMinecraft = nil
	if s := Compare(l, m); !slices.Equal(s.Changed, []string{"a", "b"}) {
		t.Errorf("version not accepted any more: %+v", s)
	}

	m.Minecraft = "1.21.4"
	if !Compare(l, m).Pack {
		t.Error("pack change not seen")
	}
}

func TestPrune(t *testing.T) {
	l := pack(map[string]Entry{
		"a": mod("a.jar", "b"), "b": dependency(mod("b.jar")),
		"x": dependency(mod("x.jar", "y")), "y": dependency(mod("y.jar", "x")),
	})
	if got := Prune(l); !slices.Equal(got, []string{"x", "y"}) || len(l.Entries) != 2 {
		t.Errorf("removed %v, left %d", got, len(l.Entries))
	}
}
