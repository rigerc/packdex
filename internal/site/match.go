package site

import (
	"cmp"
	"maps"
	"slices"

	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/model"
)

// Identity is what tells whether projects of two packs are the same, and in the
// same version. It is never shown, apart from Version.
type Identity struct {
	Projects []string // IDs on Modrinth and CurseForge
	Files    []string // the files, by their IDs and hashes
	Mods     []string // the IDs that the jar gives itself
	Version  string   // for people; "" when only a file name is known
	Source   model.Source
	Release  string // the version on Source, to compare with others there
	Jar      string // the version in a jar with one mod
}

func identify(e lock.Entry) Identity {
	id := Identity{Projects: nil, Files: nil, Mods: slices.Sorted(maps.Keys(e.Mods)), Version: "", Source: e.Source, Release: "", Jar: ""}
	for _, source := range slices.Sorted(maps.Keys(e.Files)) {
		f := e.Files[source]
		if source.Counterpart() != "" && f.ProjectID != "" {
			id.Projects = append(id.Projects, string(source)+" "+f.ProjectID)
		}
		if f.FileID != "" {
			id.Files = append(id.Files, string(source)+" "+f.FileID)
		}
		if f.Hashes.SHA1 != "" {
			id.Files = append(id.Files, "sha1 "+f.Hashes.SHA1)
		}
		if f.Hashes.SHA512 != "" {
			id.Files = append(id.Files, "sha512 "+f.Hashes.SHA512)
		}
	}
	if len(id.Mods) == 1 {
		id.Jar = e.Mods[id.Mods[0]]
	}
	switch e.Source {
	case model.Modrinth, model.GitHub:
		id.Version, id.Release = e.Version, e.Version
	case model.CurseForge:
		// CurseForge has no versions, only names of files.
		id.Version, id.Release = id.Jar, e.Version
	case model.URL, model.Local:
		id.Version = id.Jar
	}
	return id
}

// likeness says whether two packs have the same version of a project.
type likeness int

const (
	unclear likeness = iota
	same
	different
)

// compare only calls versions different when that is certain. The same version
// can be in different files, one for each platform, and the platforms write it
// in their own way.
func (id Identity) compare(other Identity) likeness {
	if slices.ContainsFunc(id.Files, func(f string) bool { return slices.Contains(other.Files, f) }) {
		return same
	}
	one, two := id.Jar, other.Jar
	if id.Source == other.Source && id.Release != "" && other.Release != "" {
		one, two = id.Release, other.Release
	}
	switch {
	case one == "" || two == "":
		return unclear
	case one == two:
		return same
	case id.Version == "" || other.Version == "":
		return unclear // there would be nothing to show
	default:
		return different
	}
}

// packCopy is a project as one pack has it.
type packCopy struct {
	pack    int // position in the list of pages
	project Project
}

// sharedProject is a project with the packs that have it.
type sharedProject struct {
	project Project
	copies  []packCopy // one for each pack, in the order of the pages
}

// matchProjects lists every project of the pages once, in the order of names.
// Projects are the same if they share an ID on a platform or a file, or else the
// ID that a mod gives itself. Names are never compared, because different mods
// can have the same one.
func matchProjects(pages []Page) []sharedProject {
	var items []packCopy
	for at, page := range pages {
		for _, p := range page.Projects {
			items = append(items, packCopy{pack: at, project: p})
		}
	}
	groups := newGroups(len(items))
	holders := map[string]int{}
	for at, item := range items {
		for _, key := range slices.Concat(item.project.Identity.Projects, item.project.Identity.Files) {
			if other, ok := holders[key]; ok {
				groups.join(at, other)
			} else {
				holders[key] = at
			}
		}
	}
	joinMods(groups, items)

	members := map[int][]packCopy{}
	for at, item := range items {
		root := groups.root(at)
		members[root] = append(members[root], item)
	}
	out := make([]sharedProject, 0, len(members))
	for _, root := range slices.Sorted(maps.Keys(members)) {
		out = append(out, share(members[root]))
	}
	slices.SortStableFunc(out, func(a, b sharedProject) int {
		return cmp.Or(compareNames(a.project.Name, b.project.Name), cmp.Compare(a.project.Key, b.project.Key))
	})
	return out
}

// share keeps one copy for each pack, and shows the first that has a description.
func share(items []packCopy) sharedProject {
	out := sharedProject{project: items[0].project, copies: nil}
	if at := slices.IndexFunc(items, func(c packCopy) bool { return c.project.Description != "" }); at >= 0 {
		out.project = items[at].project
	}
	for _, item := range items {
		if last := len(out.copies) - 1; last < 0 || out.copies[last].pack != item.pack {
			out.copies = append(out.copies, item)
		}
	}
	return out
}

// joinMods joins what has the same mod ID. A fork often keeps the ID of the mod
// it comes from, so an ID does not join projects that a platform keeps apart. A
// mod that is on no platform only joins one of those if there is no choice.
func joinMods(groups groups, items []packCopy) {
	mods := map[string][]int{}
	onPlatform := map[int]bool{}
	for at, item := range items {
		if len(item.project.Identity.Projects) > 0 {
			onPlatform[groups.root(at)] = true
		}
		if item.project.Type == model.TypeMod {
			for _, id := range item.project.Identity.Mods {
				mods[id] = append(mods[id], at)
			}
		}
	}
	for _, id := range slices.Sorted(maps.Keys(mods)) {
		var platform, others []int
		for _, at := range mods[id] {
			root := groups.root(at)
			if onPlatform[root] {
				platform = append(platform, root)
			} else {
				others = append(others, root)
			}
		}
		slices.Sort(platform)
		if platform = slices.Compact(platform); len(platform) == 1 {
			others = append(others, platform[0])
		}
		for _, at := range others {
			groups.join(at, others[0])
		}
		if len(platform) == 1 {
			// The group may have another root now.
			onPlatform[groups.root(platform[0])] = true
		}
	}
}

// groups is a union-find over positions. The root of a group is its first member.
type groups []int

func newGroups(n int) groups {
	g := make(groups, n)
	for i := range g {
		g[i] = i
	}
	return g
}

func (g groups) root(at int) int {
	for g[at] != at {
		g[at] = g[g[at]]
		at = g[at]
	}
	return at
}

func (g groups) join(a, b int) {
	a, b = g.root(a), g.root(b)
	g[max(a, b)] = min(a, b)
}
