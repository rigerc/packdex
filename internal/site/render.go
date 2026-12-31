package site

import (
	"bytes"
	"cmp"
	"embed"
	"fmt"
	"html/template"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/model"
)

//go:embed assets
var assets embed.FS

const (
	// minLettered is how long a list must be to get a heading for each letter and
	// a strip to jump between them.
	minLettered = 40
	// minFolder is how many files give a folder a heading of its own.
	minFolder = 3
)

type pageView struct {
	Page   Page
	InSite bool // has a front page
	// Configured is whether some mod has config files, so that the list can be
	// filtered by it.
	Configured bool
	Contents   string
	Facts      string
	Platforms  string
	Search     string
	Source     string
	Unknown    string
	Mesh       []template.CSS
	Themes     []themeView
	Sections   []sectionView
	// Lines are what the script filters by: "" has the categories and "needs" the
	// mods that others need.
	Lines  map[string][]lineView
	CSS    template.CSS
	Script template.JS
}

type lineView struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	CSS   string `json:"css"`
	// Facts of a pack: its version, Minecraft's, the loader, and then a value for
	// each of frontView.Settings.
	Facts []string `json:"facts,omitempty"`
}

type iconView struct{ Initials, URL string }

type themeView struct {
	ID    string
	Label string
	Class string
	Count int
	Stops []stopView
	Rest  int
}

type stopView struct {
	Name string
	URL  string
	Icon iconView
	Ring template.CSS
	Twin string // set when the mod may be on other lines too
}

type sectionView struct {
	ID      string
	Label   string
	Count   int
	Rows    []rowView
	Configs []configView // config files by mod
	Others  []folderView // other files by folder
}

type rowView struct {
	Letter      string // heading before the row
	Note        string
	Name        string
	Description string
	Optional    bool
	Icon        iconView
	Links       []Link
	Configs     string // how many config files it has, "" for none
	Side        string // for the script
	Mark        string // "" when needed on both
	IsMod       bool
	Categories  []categoryView
	Lines       string // IDs of its categories

	// What the script needs to group a row by dependency. The IDs of direct needs
	// come first, in the order of Needs.
	ID       string
	NeedIDs  string
	Under    string
	Needs    []string
	NeededBy string
}

type categoryView struct{ Label, Class string }

type configView struct {
	Label string
	Files []configFileView
}

type configFileView struct {
	Path     string
	Title    string // what the search finds it by
	Side     string // for the script
	Mark     string // "" when it is for both
	Settings string
	Long     bool
}

type folderView struct {
	Label   string
	Count   int
	Loose   []string
	Folders []FolderGroup
}

// Render returns the page of a pack as HTML. inSite is whether it belongs to a
// front page. The same page always gives the same bytes.
func Render(p Page, inSite bool) ([]byte, error) {
	view := newPageView(p)
	view.InSite = inSite
	var err error
	if view.CSS, view.Script, err = embedded(); err != nil {
		return nil, err
	}
	return execute("page.html", view)
}

// embedded returns the styles and the script, which every page has.
func embedded() (template.CSS, template.JS, error) {
	css, err := assets.ReadFile("assets/site.css")
	if err != nil {
		return "", "", err
	}
	script, err := assets.ReadFile("assets/site.js")
	if err != nil {
		return "", "", err
	}
	return template.CSS(string(css) + colorCSS()), template.JS(script), nil // #nosec G203 -- embedded
}

func execute[T any](name string, view T) ([]byte, error) {
	tmpl, err := template.ParseFS(assets, "assets/parts.html", "assets/"+name)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := tmpl.ExecuteTemplate(&out, name, view); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func newPageView(p Page) pageView {
	needs := MapNeeds(p.Projects)
	themes := MapThemes(p.Projects, needs)
	categories := categoryOrder(p.Projects)
	v := pageView{
		Page: p, InSite: false, Configured: false, Contents: contents(p, themes), Facts: facts(p), Platforms: inARow(platformsOf(p)),
		Search: "Search " + count(len(p.Projects), "project"), Source: source(len(needs.Lines) > 0), Unknown: "",
		Mesh: nil, Themes: nil, Sections: nil, Lines: map[string][]lineView{}, CSS: "", Script: "",
	}
	if p.Unnamed > 0 {
		files := "1 file has"
		if p.Unnamed > 1 {
			files = strconv.Itoa(p.Unnamed) + " files have"
		}
		v.Unknown = files + " no name that this page could find, so this pack may still include it."
	}
	var classes []string
	for _, theme := range themes {
		v.Themes = append(v.Themes, newThemeView(p.Projects, theme))
		classes = append(classes, classOf(theme.Category))
	}
	v.Mesh = meshStyles(classes)
	for _, category := range categories {
		v.Lines[""] = append(v.Lines[""], lineView{ID: token(category), Label: categoryLabel(category), CSS: classOf(category), Facts: nil})
	}
	colors := needColors()
	for i, mod := range needs.Lines {
		line := lineView{ID: p.Projects[mod].Key, Label: p.Projects[mod].Name, CSS: classOf(colors[i%len(colors)]), Facts: nil}
		v.Lines["needs"] = append(v.Lines["needs"], line)
	}
	for _, t := range model.Types() {
		if s := projectSection(p, t, needs, categories); s.Count > 0 {
			v.Sections = append(v.Sections, s)
		}
	}
	v.Configured = slices.ContainsFunc(p.Configs, func(g ConfigGroup) bool { return g.Project != noProject })
	for _, s := range []sectionView{configSection(p.Configs), otherSection(p.Others)} {
		if s.Count > 0 {
			v.Sections = append(v.Sections, s)
		}
	}
	return v
}

// contents says what the pack holds, and what it is about unless its own summary
// says that.
func contents(p Page, themes []Theme) string {
	var out []string
	mods := 0
	for _, x := range p.Projects {
		if x.Type == model.TypeMod {
			mods++
		}
	}
	if mods > 0 {
		out = append(out, count(mods, "mod")+".")
	}
	if len(themes) > 0 && p.Summary == "" {
		var names []string
		for _, theme := range themes[:min(len(themes), 3)] {
			names = append(names, strings.ToLower(categoryLabel(theme.Category)))
		}
		if len(names) == 1 {
			out = append(out, "The biggest theme is "+names[0]+".")
		} else {
			out = append(out, "The biggest themes are "+inARow(names)+".")
		}
	}
	if p.Unnamed > 0 {
		// Near the search, so that nobody takes a mod for missing that is only
		// without a name.
		out = append(out, count(p.Unnamed, "more file")+" could not be identified.")
	}
	return strings.Join(out, " ")
}

func facts(p Page) string {
	text := fmt.Sprintf("Version %s, Minecraft %s, %s", p.Version, p.Minecraft, loaderOf(p))
	if p.Memory != 0 {
		text += ", " + memorySize(p.Memory) + " of memory recommended"
	}
	return text
}

func loaderOf(p Page) string {
	return loader.Display(p.Loader.Name) + " " + p.Loader.Version
}

// platformsOf lists where the projects have pages.
func platformsOf(p Page) []string {
	found := map[string]bool{}
	for _, x := range p.Projects {
		for _, link := range x.Links {
			found[link.Label] = true
		}
	}
	return slices.DeleteFunc([]string{labelModrinth, labelCurseForge, labelGitHub}, func(l string) bool { return !found[l] })
}

func source(dependencies bool) string {
	text := "Descriptions and icons come from the pages of the projects, and categories from Modrinth." +
		" Projects without a Client or Server mark are needed on both."
	if dependencies {
		text += " Dependencies are those that mod authors list on Modrinth and CurseForge, and in the mods themselves."
	}
	return text
}

func newThemeView(projects []Project, theme Theme) themeView {
	v := themeView{
		ID: token(theme.Category), Label: categoryLabel(theme.Category), Class: classOf(theme.Category),
		Count: theme.Count, Stops: nil, Rest: theme.Count - len(theme.Mods),
	}
	for _, mod := range theme.Mods {
		p := projects[mod]
		on := slices.DeleteFunc(slices.Clone(p.Categories), plain)
		stop := stopView{Name: shortName(p.Name), URL: "", Icon: iconOf(p), Ring: "", Twin: ""}
		for i := range on {
			on[i] = classOf(on[i])
		}
		stop.Ring = ringStyle(on)
		if len(on) > 1 {
			stop.Twin = p.Key
		}
		if len(p.Links) > 0 {
			stop.URL = p.Links[0].URL
		}
		v.Stops = append(v.Stops, stop)
	}
	return v
}

// categoryOrder lists the categories of the mods, the most common first.
func categoryOrder(projects []Project) []string {
	counts := map[string]int{}
	for _, p := range projects {
		if p.Type == model.TypeMod {
			for _, category := range p.Categories {
				counts[category]++
			}
		}
	}
	return slices.SortedFunc(maps.Keys(counts), func(a, b string) int {
		return cmp.Or(cmp.Compare(counts[b], counts[a]), cmp.Compare(a, b))
	})
}

func projectSection(page Page, t model.Type, needs Needs, categories []string) sectionView {
	projects := page.Projects
	configs := map[int]int{}
	for _, g := range page.Configs {
		configs[g.Project] = len(g.Files)
	}
	s := sectionView{ID: string(t), Label: typeLabel(t), Count: 0, Rows: nil, Configs: nil, Others: nil}
	for at, p := range projects {
		if p.Type != t {
			continue
		}
		row := newRowView(p)
		if n := configs[at]; n > 0 {
			row.Configs = count(n, "config file")
		}
		if t == model.TypeMod {
			row.addCategories(p, categories)
			if len(needs.Lines) > 0 {
				row.addNeeds(projects, needs, at)
			}
		}
		s.Rows = append(s.Rows, row)
	}
	s.Count = len(s.Rows)
	if s.Count < minLettered {
		return s
	}
	last := ""
	for i := range s.Rows {
		if letter := letterOf(s.Rows[i].Name); letter != last {
			s.Rows[i].Letter, last = letter, letter
		}
	}
	s.Rows[0].Note = "No mark: needed on both"
	return s
}

func newRowView(p Project) rowView {
	return rowView{
		Letter: "", Note: "", Name: p.Name, Description: p.Description, Optional: p.Optional, Icon: iconOf(p), Links: p.Links, Configs: "",
		Side: strings.ToUpper(string(p.Side)), Mark: markOf(p.Side), IsMod: false, Categories: nil, Lines: "",
		ID: "", NeedIDs: "", Under: "", Needs: nil, NeededBy: "",
	}
}

// markOf is "" for what is on both sides.
func markOf(side model.Side) string {
	switch side {
	case model.SideClient:
		return "Client"
	case model.SideServer:
		return "Server"
	default:
		return ""
	}
}

func (r *rowView) addCategories(p Project, order []string) {
	r.IsMod = true
	var ids []string
	for _, category := range order {
		if slices.Contains(p.Categories, category) {
			r.Categories = append(r.Categories, categoryView{Label: categoryLabel(category), Class: classOf(category)})
			ids = append(ids, token(category))
		}
	}
	r.Lines = strings.Join(ids, " ")
}

func (r *rowView) addNeeds(projects []Project, needs Needs, at int) {
	need := needs.Mods[at]
	var ids []string
	for _, mod := range need.Direct {
		r.Needs = append(r.Needs, projects[mod].Name)
		ids = append(ids, projects[mod].Key)
	}
	for _, mod := range need.Indirect {
		ids = append(ids, projects[mod].Key)
	}
	r.NeedIDs = strings.Join(ids, " ")
	if need.Dependents > 0 {
		r.ID, r.NeededBy = projects[at].Key, count(need.Dependents, "mod")
	}
	if need.Group != noLine {
		r.Under = projects[need.Group].Key
	}
}

func configSection(groups []ConfigGroup) sectionView {
	s := sectionView{ID: "config", Label: "Config files", Count: 0, Rows: nil, Configs: nil, Others: nil}
	for _, g := range groups {
		s.Count += len(g.Files)
		v := configView{Label: g.Label, Files: nil}
		for _, f := range g.Files {
			title := f.Path
			if g.Project != noProject {
				title = g.Label + " " + title
			}
			v.Files = append(v.Files, configFileView{
				Path: f.Path, Title: title, Side: strings.ToUpper(string(f.Side)), Mark: markOf(f.Side), Settings: f.Settings, Long: f.Long,
			})
		}
		s.Configs = append(s.Configs, v)
	}
	return s
}

func otherSection(groups []FolderGroup) sectionView {
	s := sectionView{ID: "other", Label: "Other files", Count: 0, Rows: nil, Configs: nil, Others: nil}
	for _, g := range groups {
		s.Count += len(g.Files)
		v := folderView{Label: cmp.Or(g.Folder, "Game folder"), Count: len(g.Files), Loose: nil, Folders: nil}
		folders := map[string][]string{}
		for _, file := range g.Files {
			if folder, rest, below := strings.Cut(file, "/"); below {
				folders[folder] = append(folders[folder], rest)
			}
		}
		for _, file := range g.Files {
			if folder, _, _ := strings.Cut(file, "/"); len(folders[folder]) < minFolder {
				v.Loose = append(v.Loose, file)
			}
		}
		for _, folder := range slices.Sorted(maps.Keys(folders)) {
			if files := folders[folder]; len(files) >= minFolder {
				v.Folders = append(v.Folders, FolderGroup{Folder: folder, Files: files})
			}
		}
		s.Others = append(s.Others, v)
	}
	return s
}

func typeLabel(t model.Type) string {
	switch t {
	case model.TypeResourcePack:
		return "Resource packs"
	case model.TypeShader:
		return "Shaders"
	default:
		return "Mods"
	}
}

// iconOf has the initials that show while the icon loads, and stay if it fails.
func iconOf(p Project) iconView {
	parts := words(p.Name)
	initials := "?"
	switch {
	case len(parts) == 1:
		initials = string([]rune(parts[0])[:min(2, utf8.RuneCountInString(parts[0]))])
	case len(parts) > 1:
		first, _ := utf8.DecodeRuneInString(parts[0])
		second, _ := utf8.DecodeRuneInString(parts[1])
		initials = string([]rune{first, second})
	}
	return iconView{Initials: strings.ToUpper(initials), URL: p.IconURL}
}

// shortName leaves out what authors add after the name, such as "(JEI)" or
// " - Dynamic Lights".
func shortName(name string) string {
	runes := []rune(name)
	for i := 0; i+1 < len(runes); i++ {
		if runes[i] == ' ' && strings.ContainsRune("-–|([", runes[i+1]) {
			return cmp.Or(strings.TrimSpace(string(runes[:i])), name)
		}
	}
	return name
}

// letterOf is the heading of a name in a sorted list. What comes before A or
// after Z shares one heading, so that no heading comes twice.
func letterOf(name string) string {
	first, _ := utf8.DecodeRuneInString(sortName(name))
	switch {
	case first == utf8.RuneError || first < 'a':
		return "#"
	case first > 'z':
		return "Other"
	default:
		return string(unicode.ToUpper(first))
	}
}

// categoryLabel turns "game-mechanics" into "Game mechanics".
func categoryLabel(slug string) string {
	label := strings.ToLower(strings.Join(words(slug), " "))
	first, size := utf8.DecodeRuneInString(label)
	if size == 0 {
		return "Other"
	}
	return string(unicode.ToUpper(first)) + label[size:]
}

// token makes a category safe for a list of IDs and for the address.
func token(category string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, strings.ToLower(category))
}

func count(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return strconv.Itoa(n) + " " + noun
}

// inARow writes "a, b and c".
func inARow(parts []string) string {
	if len(parts) < 2 {
		return strings.Join(parts, "")
	}
	last := len(parts) - 1
	return strings.Join(parts[:last], ", ") + " and " + parts[last]
}
