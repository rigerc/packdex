package resolve

import (
	"slices"
	"testing"

	"github.com/rigerc/packdex/internal/jar"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
)

func needs(rng string, side model.Side) []model.Requirement {
	return []model.Requirement{{Range: rng, Side: side}}
}

// jarred is a mod entry with one own mod named like its key.
func jarred(key, version string, side model.Side, nested map[string]string, requires map[string][]model.Requirement) lock.Entry {
	var e lock.Entry
	e.Type, e.Side, e.Request = model.TypeMod, side, &manifest.Request{}
	if nested == nil {
		nested = map[string]string{}
	}
	ReadInto(&e, model.LoaderNeoForge, jar.Metadata{Name: "", Mods: map[string]string{key: version}, Nested: nested, Requires: requires})
	return e
}

// TestCheckModsAnyCopy: NeoForge starts the newest copy of a mod, while Fabric and
// Quilt look for one that suits everybody.
func TestCheckModsAnyCopy(t *testing.T) {
	for name, want := range map[string]int{model.LoaderNeoForge: 1, model.LoaderFabric: 0, model.LoaderQuilt: 0} {
		rng := "^11.0"
		if name == model.LoaderNeoForge {
			rng = "[11,12)"
		}
		l := &lock.Lock{Loader: model.Loader{Name: name}, Entries: map[string]lock.Entry{
			"a":     jarred("a", "1", model.SideBoth, nil, map[string][]model.Requirement{"cloth": needs(rng, model.SideBoth)}),
			"cloth": jarred("cloth", "11.1", model.SideBoth, nil, nil),
			"nests": jarred("nests", "1", model.SideBoth, map[string]string{"cloth": "13.0"}, nil),
		}}
		if got := CheckMods(l, nil, false); len(got) != want {
			t.Errorf("%s: %v", name, got)
		}
		delete(l.Entries, "cloth")
		if got := CheckMods(l, nil, false); len(got) != 1 || got[0].Have != "13.0" {
			t.Errorf("%s without a fitting copy: %v", name, got)
		}
	}
}

func TestCheckMods(t *testing.T) {
	const both, client, server = model.SideBoth, model.SideClient, model.SideServer
	off := false
	wants := func(rng string, side model.Side) lock.Entry {
		return jarred("a", "1", both, nil, map[string][]model.Requirement{"lib": needs(rng, side), "java": needs("[99,)", both), "neoforge": needs("[99,)", both)})
	}
	lib := func(version string, side model.Side) lock.Entry { return jarred("lib", version, side, nil, nil) }
	nests := func(version string) lock.Entry {
		return jarred("n", "1", both, map[string]string{"lib": version}, nil)
	}
	unread := func(side model.Side) lock.Entry {
		e := jarred("u", "1", side, nil, nil)
		e.NestedMods = nil
		return e
	}
	ignoring := func(key string) lock.Entry {
		e := wants("[2,)", both)
		e.Request.IgnoreDependencies = []string{key}
		return e
	}
	pack := jarred("p", "1", both, nil, nil)
	pack.Type, pack.NestedMods = model.TypeResourcePack, nil
	tests := []struct {
		name     string
		entries  map[string]lock.Entry
		settings map[string]manifest.Entry
		unlisted bool
		want     []string
	}{
		{name: "missing", entries: map[string]lock.Entry{"a": wants("[2,)", both)}, want: []string{`a needs the mod "lib" [2,), but nothing in the pack that starts on has it`}},
		{name: "missing, any version", entries: map[string]lock.Entry{"a": wants("", both)}, want: []string{`a needs the mod "lib", but nothing in the pack that starts on has it`}},
		{name: "present", entries: map[string]lock.Entry{"a": wants("[2,)", both), "lib": lib("2.1", both)}},
		{name: "too old", entries: map[string]lock.Entry{"a": wants("[2,)", both), "lib": lib("1.9", both)}, want: []string{`a needs the mod "lib" [2,), but the pack has 1.9 (in lib)`}},
		{name: "unknown version", entries: map[string]lock.Entry{"a": wants("[2,)", both), "lib": lib("", both)}},
		{name: "unreadable range", entries: map[string]lock.Entry{"a": wants("[2", both), "lib": lib("1", both)}},
		{name: "nested", entries: map[string]lock.Entry{"a": wants("[2,)", both), "n": nests("2")}},
		{name: "newest copy counts", entries: map[string]lock.Entry{"a": wants("[2,)", both), "lib": lib("1.9", both), "n": nests("2.10")}},
		{name: "newest copy is too new", entries: map[string]lock.Entry{"a": wants("[1,2)", both), "lib": lib("1.9", both), "n": nests("2.10")}, want: []string{`a needs the mod "lib" [1,2), but the pack has 2.10 (in n)`}},
		{name: "on one side only", entries: map[string]lock.Entry{"a": wants("", both), "lib": lib("1", client)}, want: []string{`a needs the mod "lib" on the server, but nothing in the pack that starts on has it`}},
		{name: "needed on that side only", entries: map[string]lock.Entry{"a": wants("", client), "lib": lib("1", client)}},
		{name: "side from the manifest", entries: map[string]lock.Entry{"a": wants("", both), "lib": lib("1", client)}, settings: map[string]manifest.Entry{"a": {Side: client}}},
		{name: "starts off", entries: map[string]lock.Entry{"a": wants("", both), "lib": lib("1", both)}, settings: map[string]manifest.Entry{"lib": {Optional: true, Default: &off}}, want: []string{`a needs the mod "lib", but nothing in the pack that starts on has it`}},
		{name: "needer starts off", entries: map[string]lock.Entry{"a": wants("", both)}, settings: map[string]manifest.Entry{"a": {Optional: true, Default: &off}}},
		{name: "ignored by mod ID", entries: map[string]lock.Entry{"a": ignoring("lib")}},
		{name: "ignored by key", entries: map[string]lock.Entry{"a": ignoring("n"), "n": nests("1")}},
		{name: "a jar was not read", entries: map[string]lock.Entry{"a": wants("", both), "u": unread(both)}},
		{name: "a jar was not read on one side", entries: map[string]lock.Entry{"a": wants("", both), "u": unread(server)}, want: []string{`a needs the mod "lib" on the client, but nothing in the pack that starts on has it`}},
		{name: "jars outside the lock", entries: map[string]lock.Entry{"a": wants("", both)}, unlisted: true},
		{name: "a resource pack has no mods", entries: map[string]lock.Entry{"a": wants("", both), "lib": lib("1", both), "p": pack}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, p := range CheckMods(&lock.Lock{Loader: model.Loader{Name: model.LoaderNeoForge}, Entries: tt.entries}, testManifest(tt.settings), tt.unlisted) {
				got = append(got, p.String())
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("got %q", got)
			}
		})
	}
	l := &lock.Lock{Loader: model.Loader{Name: model.LoaderNeoForge}, Entries: map[string]lock.Entry{"p": pack, "u": unread(both), "a": wants("", both)}}
	if got := Unread(l); !slices.Equal(got, []string{"u"}) {
		t.Fatalf("unread = %v", got)
	}
}

func TestCheckModsServerModsOnClient(t *testing.T) {
	l := &lock.Lock{Loader: model.Loader{Name: model.LoaderNeoForge}, Entries: map[string]lock.Entry{
		"a":   jarred("a", "1", model.SideBoth, nil, map[string][]model.Requirement{"lib": needs("", model.SideBoth)}),
		"lib": jarred("lib", "1", model.SideServer, nil, nil),
	}}
	m := testManifest(nil)
	if got := CheckMods(l, m, false); len(got) != 1 || got[0].Side != model.SideClient {
		t.Fatalf("without the setting: %v", got)
	}
	m.ServerModsOnClient = true
	if got := CheckMods(l, m, false); len(got) != 0 {
		t.Fatalf("with the setting: %v", got)
	}
}

func TestNewModProblems(t *testing.T) {
	p := ModProblem{Key: "a", Mod: "x", Code: WarnModMissing, Side: model.SideBoth}
	onServer, version := p, p
	onServer.Side, version.Code = model.SideServer, WarnModVersion
	if got := NewModProblems([]ModProblem{p}, []ModProblem{p, onServer, version}); len(got) != 1 || got[0] != version {
		t.Fatalf("got %v", got)
	}
	if got := NewModProblems([]ModProblem{onServer}, []ModProblem{p}); len(got) != 1 {
		t.Fatalf("a problem that spread is new: %v", got)
	}
}
