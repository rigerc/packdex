package site

import (
	"reflect"
	"slices"
	"testing"

	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
)

func entry(name string, source model.Source, files ...model.Source) lock.Entry {
	var e lock.Entry
	e.Type, e.Name, e.Side, e.Source = model.TypeMod, name, model.SideBoth, source
	e.Files = map[model.Source]model.FileRef{}
	for _, s := range append(files, source) {
		var f model.FileRef
		f.Source, f.ProjectID, f.Filename = s, "id-"+string(s), "secret-file-1.0.jar"
		if s == model.GitHub {
			f.Repo = "owner/hub"
		}
		e.Files[s] = f
	}
	return e
}

func pageOf(entries map[string]lock.Entry, details map[string]Details, files ...string) Page {
	var m manifest.Manifest
	m.Name, m.Version, m.Summary, m.Minecraft = "Demo", "1.0", " About it. ", "1.21.1"
	m.Loader = model.Loader{Name: "neoforge", Version: "21.1.269"}
	var client, optional manifest.Entry
	client.Side, optional.Optional = model.SideClient, true
	var forced manifest.Entry
	forced.Side = model.SideBoth
	m.Mods = map[string]manifest.Entry{"client": client, "optional": optional, "forced": forced}
	l := &lock.Lock{Minecraft: m.Minecraft, Loader: m.Loader, Entries: entries}
	list := make([]File, len(files))
	for i, file := range files {
		list[i] = File{Path: file, Side: model.SideBoth, Data: nil}
	}
	return NewPage(Input{Manifest: &m, Lock: l, Details: details, Files: list})
}

func find(t *testing.T, p Page, key string) Project {
	t.Helper()
	at := slices.IndexFunc(p.Projects, func(p Project) bool { return p.Key == key })
	if at < 0 {
		t.Fatalf("no %s in %+v", key, p.Projects)
	}
	return p.Projects[at]
}

func TestPageFactsAndOrder(t *testing.T) {
	p := pageOf(map[string]lock.Entry{
		"z": entry("[Let's Do] Vinery", model.Modrinth), "a": entry("zeta", model.Modrinth),
		"b": entry("Alpha", model.Modrinth), "c": entry("beta", model.Modrinth),
	}, nil)
	var names []string
	for _, x := range p.Projects {
		names = append(names, x.Name)
	}
	if want := []string{"Alpha", "beta", "[Let's Do] Vinery", "zeta"}; !slices.Equal(names, want) {
		t.Fatalf("names = %q", names)
	}
	if p.Name != "Demo" || p.Version != "1.0" || p.Summary != "About it." || p.Minecraft != "1.21.1" || p.Loader.Version != "21.1.269" {
		t.Fatalf("page = %+v", p)
	}
}

func TestProjectDetails(t *testing.T) {
	unknown := entry("Unknown", model.CurseForge)
	unknown.Side = ""
	forced := entry("Forced", model.Modrinth)
	forced.Side = model.SideClient
	p := pageOf(map[string]lock.Entry{
		"client": entry("Old name", model.Modrinth, model.CurseForge), "optional": unknown, "bare": entry("Bare", model.Modrinth),
		"hub": entry("Hub", model.GitHub), "forced": forced,
	}, map[string]Details{
		"client": {
			Name: " New name ", Description: " Text ", IconURL: "https://cdn.test/i.png",
			Categories: []string{"magic", "food", "magic"}, Downloads: 5,
			PageURLs: map[model.Source]string{model.Modrinth: "https://modrinth.com/mod/new"},
		},
		"bare": {
			Name: "", Description: "", IconURL: "http://cdn.test/i.png", Categories: nil, Downloads: 0,
			PageURLs: map[model.Source]string{model.Modrinth: "javascript:alert(1)"},
		},
	})
	want := Project{
		Key: "client", Name: "New name", Description: "Text", Type: model.TypeMod, Side: model.SideClient, Optional: false,
		Categories: []string{"food", "magic"}, IconURL: "https://cdn.test/i.png",
		Links: []Link{
			{Label: "Modrinth", URL: "https://modrinth.com/mod/new"},
			{Label: "CurseForge", URL: "https://www.curseforge.com/projects/id-curseforge"},
		},
		Identity: Identity{
			Projects: []string{"curseforge id-curseforge", "modrinth id-modrinth"}, Files: nil, Mods: nil,
			Version: "", Source: model.Modrinth, Release: "", Jar: "",
		},
		Needs: nil, Downloads: 5,
	}
	if got := find(t, p, "client"); !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
	if got := find(t, p, "optional"); !got.Optional || got.Side != model.SideBoth || got.Name != "Unknown" {
		t.Fatalf("optional = %+v", got)
	}
	if got := find(t, p, "forced"); got.Side != model.SideClient {
		t.Fatalf("a client mod that the pack has on both sides: %+v", got)
	}
	bare := find(t, p, "bare")
	if bare.IconURL != "" || len(bare.Links) != 1 || bare.Links[0].URL != "https://modrinth.com/mod/id-modrinth" {
		t.Fatalf("unsafe addresses: %+v", bare)
	}
	if got := find(t, p, "hub"); got.Name != "Hub" || len(got.Links) != 1 || got.Links[0].URL != "https://github.com/owner/hub" {
		t.Fatalf("hub = %+v", got)
	}
}

func TestFileNamesAreNotShown(t *testing.T) {
	named := entry("secret-file-1.0", model.Local)
	named.Mods = map[string]string{"my_own_mod": "1.0"}
	several := entry("secret-file-1.0.jar", model.URL)
	several.Mods = map[string]string{"a": "1", "b": "1"}
	symbols := entry("secret-file-1.0", model.Local)
	symbols.Mods = map[string]string{"--": "1"}
	pack, shader := entry("secret-file-1.0", model.URL), entry("", model.URL)
	pack.Type, shader.Type = model.TypeResourcePack, model.TypeShader
	p := pageOf(map[string]lock.Entry{
		"named": named, "several": several, "symbols": symbols, "pack": pack, "shader": shader, "given": entry("Given", model.Local),
	}, nil)
	for key, want := range map[string]string{
		"named": "My own mod", "several": "Unnamed mod", "symbols": "Unnamed mod",
		"pack": "Unnamed resource pack", "shader": "Unnamed shader", "given": "Given",
	} {
		if got := find(t, p, key); got.Name != want || got.Links != nil {
			t.Errorf("%s = %+v, want the name %q", key, got, want)
		}
	}
}

func TestNeedsComeFromPlatformsAndJars(t *testing.T) {
	need := func(e lock.Entry, ids ...string) lock.Entry {
		e.Requirements = map[string][]model.Requirement{}
		for _, id := range ids {
			e.Requirements[id] = []model.Requirement{{Range: "", Side: ""}}
		}
		return e
	}
	mods := func(name string, own string, nested ...string) lock.Entry {
		e := entry(name, model.Modrinth)
		e.Mods, e.NestedMods = map[string]string{own: ""}, map[string]string{}
		for _, id := range nested {
			e.NestedMods[id] = ""
		}
		return e
	}
	addon := need(mods("Addon", "addon", "inside"), "base", "lib", "twice", "inside", "absent", "neoforge", "skipped", "byid", "addon")
	addon.Dependencies = []string{"declared", "gone"}
	var request manifest.Request
	request.IgnoreDependencies = []string{"skip", "byid"}
	addon.Request = &request
	p := pageOf(map[string]lock.Entry{
		"addon": addon, "base": mods("Base", "base"), "declared": mods("Declared", "declared"),
		"one": mods("One", "one", "lib", "twice", "base"), "two": mods("Two", "two", "twice"),
		"skip": mods("Skip", "skipped"), "id": mods("Id", "byid"),
	}, nil)
	var got []string
	for _, at := range find(t, p, "addon").Needs {
		got = append(got, p.Projects[at].Key)
	}
	if !slices.Equal(got, []string{"base", "declared", "one"}) {
		t.Fatalf("needs = %v", got)
	}
	if got := find(t, p, "base").Needs; got != nil {
		t.Fatalf("base needs %v", got)
	}
}

func TestConfigFiles(t *testing.T) {
	p := pageOf(nil, nil,
		"config/b.toml", "config/a/x.toml", "options.txt", "kubejs/server.js", "kubejs/server.js", "ops", "config/.secret/x", ".hidden", "config/.x",
		"config/embersquesting/books/hidden.json", "Config/EmbersQuesting/x.json",
		"mods/one.jar", "mods/one.jar", "mods/deep/two.JAR", "mods/note.txt",
		"resourcepacks/pack.zip", "resourcepacks/open/pack.mcmeta", "resourcepacks/open/assets/x.png", "shaderpacks/s.zip.txt",
	)
	others := []FolderGroup{{Folder: "", Files: []string{"ops"}}, {Folder: "kubejs", Files: []string{"server.js"}}}
	if !reflect.DeepEqual(p.Others, others) || p.Unnamed != 4 {
		t.Fatalf("others = %+v, unnamed = %d", p.Others, p.Unnamed)
	}
	var configs []string
	for _, g := range p.Configs {
		for _, f := range g.Files {
			configs = append(configs, f.Path)
		}
	}
	if want := []string{"options.txt", "config/b.toml", "config/a/x.toml"}; !slices.Equal(configs, want) {
		t.Fatalf("configs = %v", configs)
	}
}
