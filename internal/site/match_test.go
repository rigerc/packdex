package site

import (
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/model"
)

// withKeys makes a mod whose keys start with "file", "mod" or a platform.
func withKeys(name string, keys ...string) Project {
	p := mod(name)
	for _, key := range keys {
		kind, value, _ := strings.Cut(key, " ")
		switch kind {
		case "file":
			p.Identity.Files = append(p.Identity.Files, value)
		case "mod":
			p.Identity.Mods = append(p.Identity.Mods, value)
		default:
			p.Identity.Projects = append(p.Identity.Projects, key)
		}
	}
	return p
}

func packOf(slug string, projects ...Project) Page {
	p := pageWith(projects...)
	p.Slug, p.Name = slug, strings.ToUpper(slug)
	return p
}

// groupsOf writes each shared project as "name: packs".
func groupsOf(pages ...Page) []string {
	var out []string
	for _, s := range matchProjects(pages) {
		text := s.project.Name + ":"
		for _, c := range s.copies {
			text += " " + pages[c.pack].Slug
		}
		out = append(out, text)
	}
	return out
}

func TestProjectsAreMatchedByIdentity(t *testing.T) {
	for name, tt := range map[string]struct {
		pages []Page
		want  []string
	}{
		"platform": {
			[]Page{packOf("one", withKeys("A", "modrinth a")), packOf("two", withKeys("Renamed", "modrinth a", "curseforge 1")), packOf("three", withKeys("C", "curseforge 1"))},
			[]string{"A: one two three"},
		},
		"file":            {[]Page{packOf("one", withKeys("A", "file x")), packOf("two", withKeys("B", "file x"))}, []string{"A: one two"}},
		"never by name":   {[]Page{packOf("one", withKeys("A", "modrinth a")), packOf("two", withKeys("A", "modrinth b"))}, []string{"A: one", "A: two"}},
		"mod ID":          {[]Page{packOf("one", withKeys("A", "mod m")), packOf("two", withKeys("B", "modrinth b", "mod m"))}, []string{"A: one two"}},
		"forks stay":      {[]Page{packOf("one", withKeys("A", "modrinth a", "mod m")), packOf("two", withKeys("B", "modrinth b", "mod m"))}, []string{"A: one", "B: two"}},
		"no clear choice": {[]Page{packOf("one", withKeys("A", "modrinth a", "mod m")), packOf("two", withKeys("B", "modrinth b", "mod m")), packOf("three", withKeys("C", "mod m"))}, []string{"A: one", "B: two", "C: three"}},
		"twice in a pack": {[]Page{packOf("one", withKeys("A", "mod m"), withKeys("B", "mod m"))}, []string{"A: one"}},
		"joined first": {
			[]Page{packOf("one", withKeys("A", "mod m"), withKeys("Z", "modrinth z", "mod n")), packOf("two", withKeys("B", "modrinth b", "mod m", "mod n"))},
			[]string{"A: one two", "Z: one"},
		},
	} {
		if got := groupsOf(tt.pages...); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %q, want %q", name, got, tt.want)
		}
	}
	// The first copy with a description is shown.
	described := withKeys("B", "modrinth a")
	described.Description = "text"
	if got := groupsOf(packOf("one", withKeys("A", "modrinth a")), packOf("two", described)); !slices.Equal(got, []string{"B: one two"}) {
		t.Errorf("described: %q", got)
	}
}

func TestIdentify(t *testing.T) {
	locked := func(source model.Source, version string, mods map[string]string) lock.Entry {
		e := entry("Name", source)
		e.Version, e.Mods = version, mods
		f := e.Files[source]
		f.FileID, f.Hashes.SHA1, f.Hashes.SHA512 = "f", "a", "b"
		e.Files[source] = f
		return e
	}
	one := map[string]string{"m": "2.0"}
	got := identify(locked(model.Modrinth, "mc-2.0", one))
	if got.Version != "mc-2.0" || got.Jar != "2.0" || !slices.Equal(got.Projects, []string{"modrinth id-modrinth"}) ||
		!slices.Equal(got.Files, []string{"modrinth f", "sha1 a", "sha512 b"}) || !slices.Equal(got.Mods, []string{"m"}) {
		t.Fatalf("modrinth: %+v", got)
	}
	// The other sources have the name of a file instead of a version.
	for _, source := range []model.Source{model.CurseForge, model.Local, model.URL} {
		if got := identify(locked(source, "secret-file-1.0", one)); got.Version != "2.0" {
			t.Errorf("%s: %+v", source, got)
		}
		if got := identify(locked(source, "secret-file-1.0", map[string]string{"a": "1", "b": "1"})); got.Version != "" || got.Jar != "" {
			t.Errorf("%s with two mods: %+v", source, got)
		}
	}
	if got := identify(locked(model.GitHub, "v2", nil)); got.Version != "v2" || got.Projects != nil {
		t.Errorf("github: %+v", got)
	}
}

func TestVersionsAreOnlyDifferentIfThatIsCertain(t *testing.T) {
	id := func(source model.Source, release, jar, file string) Identity {
		version := jar
		if source == model.Modrinth {
			version = release
		}
		return Identity{Projects: nil, Files: []string{file}, Mods: nil, Version: version, Source: source, Release: release, Jar: jar}
	}
	mr, cf, local := model.Modrinth, model.CurseForge, model.Local
	for _, tt := range []struct {
		a, b Identity
		want likeness
	}{
		{id(mr, "1", "", "x"), id(cf, "z", "", "x"), same},
		{id(mr, "1", "", "x"), id(mr, "1", "", "y"), same},
		{id(mr, "1", "9", "x"), id(mr, "2", "9", "y"), different}, // the jar never changes its version
		{id(mr, "mc-1", "1", "x"), id(cf, "file-1", "1", "y"), same},
		{id(mr, "mc-1", "1", "x"), id(cf, "file-2", "2", "y"), different},
		{id(mr, "1", "", "x"), id(cf, "file-2", "2", "y"), unclear},
		{id(cf, "file-1", "", "x"), id(cf, "file-2", "", "y"), unclear},
		{id(cf, "file-1", "1", "x"), id(cf, "file-2", "2", "y"), different},
		{id(local, "", "1", "x"), id(local, "", "", "y"), unclear},
	} {
		if got := tt.a.compare(tt.b); got != tt.want || tt.b.compare(tt.a) != got {
			t.Errorf("%+v and %+v: %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}
