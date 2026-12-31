package site

import (
	"encoding/json"
	"fmt"
	"html/template"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/rigerc/packdex/internal/model"
)

// packColors are the colours of the packs on the front page, in their order.
func packColors() []lineColor {
	return []lineColor{
		{"p-0", "#c9200f", "#ff3b30"},
		{"p-1", "#8a5a00", "#ffb800"},
		{"p-2", "#0b7479", "#19c3c9"},
		{"p-3", "#6a42d6", "#a78bfa"},
		{"p-4", "#0f7a3d", "#38c172"},
		{"p-5", "#c21f6a", "#ff5fa2"},
		{"p-6", "#0b62c4", "#3d9bff"},
		{"p-7", "#a35400", "#ff9f1c"},
	}
}

func packClass(at int) string { return "p-" + strconv.Itoa(at%len(packColors())) }

type frontView struct {
	Summary string
	Overlap string
	Search  string
	Count   int
	Mesh    []template.CSS
	Packs   []packView
	Rows    []sharedRow
	// Settings are the labels of the settings that a comparison shows.
	Settings []string
	Lines    map[string][]lineView
	CSS      template.CSS
	Script   template.JS
}

type packView struct {
	Label    string
	Class    string
	Address  string
	Name     string
	Contents string
	About    string
	Facts    string
	Settings []Setting
	Stops    []stopView
	Rest     int
}

type sharedRow struct {
	Letter      string
	Name        string
	URL         string
	Description string
	Icon        iconView
	Kind        string // "" for a mod
	Lines       string // the packs that have it
	Copies      string // JSON for the script, only if some packs differ
	Only        string // where a mod comes from that nothing certain connects
	Packs       []categoryLink
}

type categoryLink struct{ Label, Class, URL string }

// RenderFront returns the page that lists several packs, every project with the
// packs that have it, and compares two of them. Each page needs its own Slug.
func RenderFront(pages []Page) ([]byte, error) {
	shared := matchProjects(pages)
	labels := packLabels(pages)
	view := frontView{
		Summary: count(len(pages), "pack") + " with " + count(len(shared), "project") + ".", Overlap: "",
		Search: "Search " + count(len(shared), "project"), Count: len(shared), Mesh: nil, Packs: nil, Rows: nil,
		Settings: sharedSettings(pages),
		Lines:    map[string][]lineView{}, CSS: "", Script: "",
	}
	several := 0
	// places finds the shared project of each project of each page.
	places := make([]map[string]int, len(pages))
	for i := range places {
		places[i] = map[string]int{}
	}
	for at, s := range shared {
		if len(s.copies) > 1 {
			several++
		}
		for _, c := range s.copies {
			places[c.pack][c.project.Key] = at
		}
		row, err := newSharedRow(s, pages, labels)
		if err != nil {
			return nil, err
		}
		view.Rows = append(view.Rows, row)
	}
	if several > 0 {
		view.Overlap = fmt.Sprintf("%d of %d are in more than one pack.", several, len(shared))
	}
	if len(view.Rows) >= minLettered {
		last := ""
		for i := range view.Rows {
			if letter := letterOf(view.Rows[i].Name); letter != last {
				view.Rows[i].Letter, last = letter, letter
			}
		}
	}
	classes := make([]string, len(pages))
	for i, p := range pages {
		classes[i] = packClass(i)
		values := []string{p.Version, p.Minecraft, loaderOf(p)}
		for _, label := range view.Settings {
			values = append(values, settingValue(p, label))
		}
		view.Lines[""] = append(view.Lines[""], lineView{ID: p.Slug, Label: labels[i], CSS: classes[i], Facts: values})
		view.Packs = append(view.Packs, newPackView(p, labels[i], classes[i], shared, places[i]))
	}
	view.Mesh = meshStyles(classes)
	var err error
	if view.CSS, view.Script, err = embedded(); err != nil {
		return nil, err
	}
	return execute("front.html", view)
}

// packLabels are the names of the packs. Those with the same name add their
// version, or their slug if that is the same too. Each name gets one kind of
// addition, or else they would be hard to tell apart.
func packLabels(pages []Page) []string {
	names, versions, twins := map[string]int{}, map[[2]string]int{}, map[string]bool{}
	for _, p := range pages {
		names[p.Name]++
		key := [2]string{p.Name, p.Version}
		versions[key]++
		twins[p.Name] = twins[p.Name] || versions[key] > 1
	}
	out := make([]string, len(pages))
	for i, p := range pages {
		switch {
		case names[p.Name] == 1:
			out[i] = p.Name
		case twins[p.Name]:
			out[i] = p.Name + " (" + p.Slug + ")"
		default:
			out[i] = p.Name + " " + p.Version
		}
	}
	return out
}

func address(p Page) string { return p.Slug + "/" + pageFile }

func newPackView(p Page, label, class string, shared []sharedProject, places map[string]int) packView {
	needs := MapNeeds(p.Projects)
	mods := mainMods(p.Projects, needs)
	v := packView{
		Label: label, Class: class, Address: address(p), Name: p.Name, Contents: "", About: p.Summary, Facts: facts(p),
		Settings: p.Settings, Stops: nil, Rest: len(p.Projects) - len(mods),
	}
	var holds []string
	for _, t := range model.Types() {
		n := 0
		for _, x := range p.Projects {
			if x.Type == t {
				n++
			}
		}
		if n > 0 {
			holds = append(holds, count(n, strings.ToLower(strings.TrimSuffix(typeLabel(t), "s"))))
		}
	}
	v.Contents = strings.Join(holds, ", ")
	if v.Contents == "" {
		v.Contents = "No projects yet"
	}
	if counts := countThemes(p.Projects); v.About == "" && len(counts) > 0 {
		var top []string
		for _, c := range counts[:min(len(counts), 3)] {
			top = append(top, strconv.Itoa(c.count)+" "+strings.ToLower(categoryLabel(c.category)))
		}
		v.About = "Includes " + inARow(top) + " mods"
	}
	for _, mod := range mods {
		x := p.Projects[mod]
		at := places[x.Key]
		var on []string
		for _, c := range shared[at].copies {
			on = append(on, packClass(c.pack))
		}
		stop := stopView{Name: shortName(x.Name), URL: "", Icon: iconOf(x), Ring: ringStyle(on), Twin: ""}
		if len(on) > 1 {
			// The entry can have another key in another pack.
			stop.Twin = "s" + strconv.Itoa(at)
		}
		if len(x.Links) > 0 {
			stop.URL = x.Links[0].URL
		}
		v.Stops = append(v.Stops, stop)
	}
	return v
}

func newSharedRow(s sharedProject, pages []Page, labels []string) (sharedRow, error) {
	row := sharedRow{
		Letter: "", Name: s.project.Name, URL: "", Description: s.project.Description, Icon: iconOf(s.project), Kind: "",
		Lines: "", Copies: "", Only: onlyIn(s), Packs: nil,
	}
	if len(s.project.Links) > 0 {
		row.URL = s.project.Links[0].URL
	}
	if s.project.Type != model.TypeMod {
		row.Kind = strings.TrimSuffix(typeLabel(s.project.Type), "s")
	}
	var slugs []string
	for _, c := range s.copies {
		slugs = append(slugs, pages[c.pack].Slug)
		row.Packs = append(row.Packs, categoryLink{
			Label: labels[c.pack], Class: packClass(c.pack),
			// The script reads the search from the address.
			URL: address(pages[c.pack]) + "#q=" + url.PathEscape(c.project.Name),
		})
	}
	row.Lines = strings.Join(slugs, " ")
	var err error
	row.Copies, err = copiesJSON(s, slugs)
	return row, err
}

// copyView is what the script needs to compare a copy with those of other packs.
// Packs are positions in the row.
type copyView struct {
	Version string `json:"version"`
	Same    []int  `json:"same,omitempty"`
	Unclear []int  `json:"unclear,omitempty"`
	At      int    `json:"at"`
}

// copiesJSON is "" if all packs have the same version.
func copiesJSON(s sharedProject, slugs []string) (string, error) {
	out := make(map[string]copyView, len(slugs))
	differs := false
	for i, one := range s.copies {
		v := copyView{Version: one.project.Identity.Version, Same: nil, Unclear: nil, At: i}
		for j, other := range s.copies {
			if i == j {
				continue
			}
			switch one.project.Identity.compare(other.project.Identity) {
			case same:
				v.Same = append(v.Same, j)
				continue
			case unclear:
				v.Unclear = append(v.Unclear, j)
			case different:
			}
			differs = true
		}
		out[slugs[i]] = v
	}
	if !differs {
		return "", nil
	}
	data, err := json.Marshal(out)
	return string(data), err
}

// onlyIn is for a mod that could be the same as one in another pack without
// anything that shows it: one that is not on Modrinth, and whose jar was not
// read.
func onlyIn(s sharedProject) string {
	if s.project.Type != model.TypeMod {
		return ""
	}
	where := "own"
	for _, c := range s.copies {
		for _, id := range c.project.Identity.Projects {
			if strings.HasPrefix(id, string(model.Modrinth)+" ") {
				return ""
			}
			where = string(model.CurseForge)
		}
	}
	if !slices.ContainsFunc(s.copies, func(c packCopy) bool { return len(c.project.Identity.Mods) == 0 }) {
		return ""
	}
	return where
}
