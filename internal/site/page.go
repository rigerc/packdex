// Package site collects and renders what the web page of a pack shows. It makes
// no requests: the caller supplies what the platforms say.
package site

import (
	"cmp"
	"maps"
	"net/url"
	"path"
	"slices"
	"strings"
	"unicode"

	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
)

// Details is what the platforms say about one project. Every field may be empty.
type Details struct {
	Name        string
	Description string
	IconURL     string
	Categories  []string
	Downloads   int64
	PageURLs    map[model.Source]string
}

// Input is what a page is made of. The lock must match the manifest.
type Input struct {
	Manifest *manifest.Manifest
	Lock     *lock.Lock
	Details  map[string]Details // by entry key
	Files    []File             // the files in files/, sorted by path
}

// Labels of links.
const (
	labelModrinth   = "Modrinth"
	labelCurseForge = "CurseForge"
	labelGitHub     = "GitHub"
)

// Link leads to a project on a platform.
type Link struct {
	Label string
	URL   string
}

// Project is one entry as the page shows it.
type Project struct {
	Key         string // unique in the pack
	Name        string
	Description string
	Type        model.Type
	Side        model.Side // never ""
	Optional    bool
	Categories  []string // sorted
	IconURL     string
	Links       []Link
	Identity    Identity
	// Needs are the projects this one cannot run without, as positions in
	// Page.Projects, sorted.
	Needs []int
	// Downloads only puts well-known projects first. It is out of date the next
	// day, so it is never shown.
	Downloads int64
}

// FolderGroup is the files of one folder in the game folder.
type FolderGroup struct {
	Folder string   // "" is the game folder itself
	Files  []string // below Folder, sorted
}

// Page is everything the page of one pack shows.
type Page struct {
	Slug      string // folder on a site with several packs; set by the caller
	Name      string
	Version   string
	Summary   string
	Minecraft string
	Loader    model.Loader
	Memory    int       // recommended for players, in MB; 0 is unset
	Settings  []Setting // only those that the pack has
	Projects  []Project // in the order of their names
	Configs   []ConfigGroup
	Others    []FolderGroup // scripts and whatever else is no config file
	// Unnamed counts the jars and packs in files/, which nothing gives a name to.
	Unnamed int
}

// NewPage puts the page of a pack together.
func NewPage(in Input) Page {
	page := Page{
		Slug: "", Name: in.Manifest.Name, Version: in.Manifest.Version, Summary: strings.TrimSpace(in.Manifest.Summary),
		Minecraft: in.Manifest.Minecraft, Loader: in.Manifest.Loader,
		Memory: in.Manifest.Java.Client.Memory, Settings: packSettings(in.Manifest), Projects: nil, Configs: nil, Others: nil, Unnamed: 0,
	}
	for _, key := range slices.Sorted(maps.Keys(in.Lock.Entries)) {
		page.Projects = append(page.Projects, newProject(in, key))
	}
	slices.SortStableFunc(page.Projects, func(a, b Project) int { return compareNames(a.Name, b.Name) })
	places := make(map[string]int, len(page.Projects))
	for i, p := range page.Projects {
		places[p.Key] = i
	}
	for key, keys := range entryNeeds(in.Lock) {
		needs := make([]int, len(keys))
		for i, k := range keys {
			needs[i] = places[k]
		}
		slices.Sort(needs)
		page.Projects[places[key]].Needs = needs
	}
	configs, others, unnamed := sortFiles(in.Files)
	page.Configs, page.Others, page.Unnamed = groupConfigs(configs, in.Lock, page.Projects, places), others, unnamed
	return page
}

func newProject(in Input, key string) Project {
	e, d := in.Lock.Entries[key], in.Details[key]
	rule, _, _ := in.Manifest.Find(key)
	side := e.EffectiveSide(in.Manifest, key)
	// Many packs mark every mod for both sides, also those that only work on one.
	if side == model.SideBoth {
		side = e.Side
	}
	if side == "" {
		side = model.SideBoth
	}
	categories := slices.Sorted(slices.Values(d.Categories))
	return Project{
		Key: key, Name: nameOf(e, d), Description: strings.TrimSpace(d.Description), Type: e.Type, Side: side,
		Optional: rule.Optional, Categories: slices.Compact(categories), IconURL: httpsURL(d.IconURL),
		Links: links(e, d), Identity: identify(e), Needs: nil, Downloads: d.Downloads,
	}
}

// NamedAfterFile reports whether the lock names an entry after its file, as it
// does for files that are on no platform. Such a name is not for the page, so
// Details should have the one that the jar gives.
func NamedAfterFile(e lock.Entry) bool {
	file := e.File().Filename
	return (e.Source == model.URL || e.Source == model.Local) &&
		(e.Name == file || e.Name == strings.TrimSuffix(file, path.Ext(file)))
}

// nameOf prefers the name in the details. Without it, an entry that is named
// after its file gets the ID that the mod gives itself, in words.
func nameOf(e lock.Entry, d Details) string {
	if name := strings.TrimSpace(d.Name); name != "" {
		return name
	}
	if name := strings.TrimSpace(e.Name); name != "" && !NamedAfterFile(e) {
		return name
	}
	if len(e.Mods) == 1 {
		for id := range e.Mods {
			if words := strings.Join(words(id), " "); words != "" {
				return strings.ToUpper(words[:1]) + words[1:]
			}
		}
	}
	switch e.Type {
	case model.TypeResourcePack:
		return "Unnamed resource pack"
	case model.TypeShader:
		return "Unnamed shader"
	default:
		return "Unnamed mod"
	}
}

func words(name string) []string {
	return strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

func links(e lock.Entry, d Details) []Link {
	var out []Link
	if f, ok := e.Files[model.Modrinth]; ok {
		address := httpsURL(d.PageURLs[model.Modrinth])
		if address == "" {
			address = "https://modrinth.com/" + string(e.Type) + "/" + url.PathEscape(f.ProjectID)
		}
		out = append(out, Link{Label: labelModrinth, URL: address})
	}
	if f, ok := e.Files[model.CurseForge]; ok {
		address := httpsURL(d.PageURLs[model.CurseForge])
		if address == "" {
			address = "https://www.curseforge.com/projects/" + url.PathEscape(f.ProjectID)
		}
		out = append(out, Link{Label: labelCurseForge, URL: address})
	}
	if f, ok := e.Files[model.GitHub]; ok {
		out = append(out, Link{Label: labelGitHub, URL: httpsURL("https://github.com/" + f.Repo)})
	}
	return out
}

// httpsURL returns value if a page may link to it, else "".
func httpsURL(value string) string {
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return ""
	}
	return value
}

// entryNeeds maps each entry to the entries it cannot run without, once each:
// those that the platforms declare, and those that bring a mod which its jar
// requires. What the pack lacks is left out, since that is often met in another
// way.
func entryNeeds(l *lock.Lock) map[string][]string {
	own, nested := map[string][]string{}, map[string][]string{}
	for _, key := range slices.Sorted(maps.Keys(l.Entries)) {
		for id := range l.Entries[key].Mods {
			own[id] = append(own[id], key)
		}
		for id := range l.Entries[key].NestedMods {
			nested[id] = append(nested[id], key)
		}
	}
	out := map[string][]string{}
	for key, e := range l.Entries {
		needs := map[string]bool{}
		for _, dependency := range e.Dependencies {
			if _, ok := l.Entries[dependency]; ok {
				needs[dependency] = true
			}
		}
		var ignored []string
		if e.Request != nil {
			ignored = e.Request.IgnoreDependencies
		}
		for id := range e.Requirements {
			if loader.Checks(l.Loader.Name, id) || slices.Contains(ignored, id) {
				continue
			}
			provider, ok := providerOf(key, own[id], nested[id])
			if ok && !slices.Contains(ignored, provider) {
				needs[provider] = true
			}
		}
		delete(needs, key)
		if len(needs) > 0 {
			out[key] = slices.Sorted(maps.Keys(needs))
		}
	}
	return out
}

// providerOf finds the entry that key needs for a mod. There is none if key
// brings the mod itself, or if any of several others would do.
func providerOf(key string, own, nested []string) (string, bool) {
	if slices.Contains(own, key) || slices.Contains(nested, key) {
		return "", false
	}
	if len(own) == 0 {
		own = nested
	}
	if len(own) != 1 {
		return "", false
	}
	return own[0], true
}

// questFolder is where Ember's Questing keeps its quests. Its file names give
// hidden chapters away.
const questFolder = "config/embersquesting/"

// sortFiles takes the config files out of what a pack brings itself, groups the
// other files by folder, and counts the jars and packs among them. An unpacked
// pack is a folder and counts once.
func sortFiles(files []File) ([]File, []FolderGroup, int) {
	var configs []File
	groups := map[string][]string{}
	unnamed := map[string]bool{}
	for _, f := range files {
		file := f.Path
		folder, rest, below := strings.Cut(file, "/")
		if !below {
			folder, rest = "", file
		}
		switch {
		case strings.HasPrefix(model.FoldPath(file), questFolder), hidden(file):
		case isConfig(file):
			configs = append(configs, f)
		case folder == model.TypeMod.Folder():
			if strings.EqualFold(path.Ext(file), ".jar") {
				unnamed[model.FoldPath(file)] = true
			}
		case folder == model.TypeResourcePack.Folder(), folder == model.TypeShader.Folder():
			name, _, unpacked := strings.Cut(rest, "/")
			if unpacked || strings.EqualFold(path.Ext(name), ".zip") {
				unnamed[model.FoldPath(folder+"/"+name)] = true
			}
		default:
			groups[folder] = append(groups[folder], rest)
		}
	}
	out := make([]FolderGroup, 0, len(groups))
	for _, folder := range slices.Sorted(maps.Keys(groups)) {
		slices.Sort(groups[folder])
		// Each side can have its own file with this name.
		out = append(out, FolderGroup{Folder: folder, Files: slices.Compact(groups[folder])})
	}
	return configs, out, len(unnamed)
}

func hidden(file string) bool {
	return slices.ContainsFunc(strings.Split(file, "/"), func(part string) bool { return strings.HasPrefix(part, ".") })
}

// sortName is what a name is sorted by: from its first letter or digit, so that
// "[Let's Do] Vinery" is under L.
func sortName(name string) string {
	return strings.ToLower(strings.TrimLeftFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }))
}

func compareNames(a, b string) int {
	return cmp.Or(cmp.Compare(sortName(a), sortName(b)), cmp.Compare(a, b))
}
