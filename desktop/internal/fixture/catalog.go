package fixture

import (
	"slices"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"
)

// project is something the fake platforms offer.
type project struct {
	slug, name, summary string
	typ                 model.Type
	version             string // the version that a pack has to begin with
	newest              string // the version that an update finds
	needs               []string
	downloads           int64
	rated               bool
}

// id is the project's ID on the fake Modrinth.
func (p project) id() string { return "ID-" + p.slug }

func (p project) hit() app.SearchHit {
	h := app.SearchHit{
		Name: p.name, Slug: p.slug, Type: p.typ, Summary: p.summary,
		From: []string{"modrinth", "curseforge"}, ModrinthID: p.id(), Downloads: p.downloads,
	}
	if p.rated {
		h.Rating = &app.Rating{Score: 4.5, Count: 12, URL: "https://moddex.gg/projects/" + p.slug + "/reviews", Attribution: app.ReviewsAttribution}
	}
	return h
}

// catalog has what real projects have and layouts trip over: long names, long
// versions, long summaries, and dependencies.
func catalog() []project {
	return []project{
		{slug: "sodium", name: "Sodium", summary: "A rendering engine that improves frame rates", typ: model.TypeMod, version: "mc1.21.1-0.6.0-neoforge", newest: "mc1.21.1-0.6.13-neoforge", downloads: 98_000_000},
		{slug: "lithium", name: "Lithium", summary: "Faster game logic", typ: model.TypeMod, version: "mc1.21.1-0.14.3-neoforge", newest: "mc1.21.1-0.15.0-neoforge", downloads: 61_000_000},
		{slug: "create", name: "Create", summary: "Building, decoration and aesthetic automation", typ: model.TypeMod, version: "6.0.4", newest: "6.0.6", downloads: 24_000_000, rated: true},
		{slug: "waystones", name: "Waystones", summary: "Teleport back to waystones", typ: model.TypeMod, version: "21.1.13", newest: "21.1.13", needs: []string{"balm"}, downloads: 9_500_000},
		{slug: "balm", name: "Balm", summary: "A library for multi-loader mods", typ: model.TypeMod, version: "21.0.31", newest: "21.0.31", downloads: 12_000_000},
		{slug: "supplementaries", name: "Supplementaries", summary: "Vanilla plus decoration", typ: model.TypeMod, version: "1.21-3.1.11-neoforge", newest: "1.21-3.1.11-neoforge", needs: []string{"moonlight"}, downloads: 7_200_000},
		{slug: "moonlight", name: "Moonlight Lib", summary: "A library mod", typ: model.TypeMod, version: "1.21-2.17.36", newest: "1.21-2.17.36", downloads: 8_100_000},
		{slug: "long-name", name: "Extraordinarily Descriptive Exploration Overhaul: The Definitive Edition", summary: "The name of this project is longer than any column", typ: model.TypeMod, version: "1.21.1-2027.01.01-beta.14+neoforge.build.20481", newest: "1.21.1-2027.01.01-beta.14+neoforge.build.20481", downloads: 1_200},
		{slug: "jade", name: "Jade", summary: "Shows information about what you are looking at", typ: model.TypeMod, version: "15.10.0", newest: "15.10.0", needs: []string{"balm"}, downloads: 55_000_000, rated: true},
		{slug: "jei", name: "Just Enough Items", summary: "View items and recipes. This summary is long on purpose, because the real ones are, and a result must still be readable when the dialog is at its smallest size.", typ: model.TypeMod, version: "19.21.0", newest: "19.21.0", downloads: 340_000, rated: true},
		{slug: "mouse-tweaks", name: "Mouse Tweaks", summary: "Better inventory handling", typ: model.TypeMod, version: "2.26.1", newest: "2.26.1", downloads: 41_000_000},
		{slug: "appleskin", name: "AppleSkin", summary: "Food and hunger on the HUD", typ: model.TypeMod, version: "3.0.6", newest: "3.0.6", downloads: 33_000_000},
		{slug: "faithful", name: "Faithful 32x", summary: "A sharper default look", typ: model.TypeResourcePack, version: "1.21.1", newest: "1.21.1", downloads: 5_000_000},
		{slug: "complementary", name: "Complementary Shaders", summary: "Shaders for every computer", typ: model.TypeShader, version: "r5.3", newest: "r5.5", downloads: 17_000_000},
	}
}

// startingSlugs are the entries that a pack has to begin with. The rest of the
// catalog is there to be added.
func startingSlugs() []string {
	return []string{"sodium", "lithium", "create", "waystones", "balm", "supplementaries", "moonlight", "long-name", "faithful", "complementary"}
}

func find(projects []project, match func(project) bool) (project, bool) {
	i := slices.IndexFunc(projects, match)
	if i < 0 {
		return project{}, false
	}
	return projects[i], true
}

// startingEntries is the content a pack has to begin with. Lithium is pinned,
// and what another entry needs is a dependency.
func startingEntries() []app.ListEntry {
	projects, slugs := catalog(), startingSlugs()
	out := make([]app.ListEntry, 0, len(slugs))
	for _, slug := range slugs {
		p, ok := find(projects, func(p project) bool { return p.slug == slug })
		if !ok {
			continue
		}
		e := entryOf(p)
		e.Dependency = slug == "balm" || slug == "moonlight"
		if slug == "lithium" {
			e.Pin = p.version
		}
		out = append(out, e)
	}
	return out
}

func entryOf(p project) app.ListEntry {
	return app.ListEntry{
		Key: p.slug, Type: p.typ, Name: p.name, Version: p.version, Side: model.SideBoth,
		Source: model.Modrinth, Pairing: model.PairSHA1, Locked: true,
	}
}
