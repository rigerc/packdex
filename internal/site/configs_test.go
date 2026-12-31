package site

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/model"
)

func withMods(name string, ids ...string) lock.Entry {
	e := entry(name, model.Modrinth)
	e.Mods = map[string]string{}
	for _, id := range ids {
		e.Mods[id] = "1"
	}
	return e
}

func TestConfigsAreUnderTheirMods(t *testing.T) {
	pack := entry("Lonely", model.Modrinth)
	pack.Type = model.TypeResourcePack
	p := pageOf(map[string]lock.Entry{
		"create": withMods("Create", "create"), "farmers-delight": withMods("Farmer's Delight", "farmersdelight"),
		"jei": entry("Just Enough Items", model.Modrinth), "lonely": pack,
		"one": withMods("One", "twin"), "two": withMods("Two", "twin"),
	}, nil,
		"config/create-client.toml", "config/create/deep/common.toml", "config/create-things.toml",
		"config/jei/jei-client.ini", "config/lonely.toml", "config/neoforge-common.toml", "config/twin.toml",
		"defaultconfigs/farmers_delight-server.toml", "options.txt",
	)
	got := map[string][]string{}
	var order []string
	for _, g := range p.Configs {
		order = append(order, g.Label)
		for _, f := range g.Files {
			got[g.Label] = append(got[g.Label], f.Path)
		}
		if g.Project != noProject && p.Projects[g.Project].Name != g.Label {
			t.Errorf("%s is at the place of %s", g.Label, p.Projects[g.Project].Name)
		}
	}
	want := map[string][]string{
		"Create":                 {"config/create-client.toml", "config/create/deep/common.toml"},
		"Farmer's Delight":       {"defaultconfigs/farmers_delight-server.toml"},
		"Just Enough Items":      {"config/jei/jei-client.ini"},
		"Minecraft and NeoForge": {"config/neoforge-common.toml", "options.txt"},
		"Not matched to a mod":   {"config/create-things.toml", "config/lonely.toml", "config/twin.toml"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("configs = %v", got)
	}
	if want := []string{"Create", "Farmer's Delight", "Just Enough Items", "Minecraft and NeoForge", "Not matched to a mod"}; !reflect.DeepEqual(order, want) {
		t.Errorf("order = %v", order)
	}
	if p := pageOf(nil, nil, "config/x.toml"); p.Configs[0].Label != "All config files" {
		t.Errorf("without a match: %+v", p.Configs)
	}
}

func TestHasSettings(t *testing.T) {
	for file, want := range map[string]bool{
		"config/a.toml": true, "Config/A.JSON5": true, "defaultconfigs/a.cfg": true, "options.txt": true, "server.properties": true,
		"config/a.png": false, "config/a": false, "config/a.snbt": false, "kubejs/a.json": false, "notes.txt": false, "ops": false,
		"config/.a.toml": false, "config/embersquesting/a.json": false, "config/FTBQuests/a.json5": false, "mods/a.json": false,
	} {
		if got := HasSettings(file); got != want {
			t.Errorf("HasSettings(%q) = %v", file, got)
		}
	}
}

func TestSettings(t *testing.T) {
	for _, c := range []struct{ name, file, in, want string }{
		{"comments", "config/a.toml", "\ufeff# About\r\n[a]\r\n\r\n\t# Range\r\n\tb = 1 # kept  \r\n", "[a]\n\tb = 1 # kept"},
		{"properties", "a.properties", "#x\n!y\na=b", "a=b"},
		{"json", "config/a.json5", "{\n  // x\n  \"#a\": 1\n}\n", "{\n  \"#a\": 1\n}"},
		{"ini", "config/a.ini", "; x\n# y\n// z", "// z"},
		{"options", optionsFile, "key_a:b\n#x\n", "key_a:b\n#x"},
		{"yaml", "config/a.yml", "a: |\n  # text\n", "a: |\n  # text"},
		{"long text", "config/a.toml", "a = '''\n# text\n'''", "a = '''\n# text\n'''"},
		{"continued", "config/a.properties", "a=b\\\n#c", "a=b\\\n#c"},
		{"only comments", "config/a.toml", "# x\n", ""},
		{"not text", "config/a.toml", "a\x00b", ""},
		{"not UTF-8", "config/a.toml", "a\xff", ""},
	} {
		got := newConfigFile(File{Path: c.file, Side: model.SideBoth, Data: []byte(c.in)})
		if got.Settings != c.want || got.Long {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	comments := append(bytes.Repeat([]byte("# x\n"), maxShown/4+1), "a = 1"...)
	for _, c := range []struct {
		data     []byte
		settings string
		long     bool
	}{
		{comments, "a = 1", false},
		{bytes.Repeat([]byte("a"), maxShown), strings.Repeat("a", maxShown), false},
		{bytes.Repeat([]byte("a"), maxShown+1), "", true},
		{bytes.Repeat([]byte("#"), MaxSettings+1), "", true},
		{append(bytes.Repeat([]byte("a"), MaxSettings), 0xc3), "", true},
	} {
		if got := newConfigFile(File{Path: "config/a.toml", Side: model.SideBoth, Data: c.data}); got.Settings != c.settings || got.Long != c.long {
			t.Errorf("%d bytes: %d shown, long = %v", len(c.data), len(got.Settings), got.Long)
		}
	}
}
