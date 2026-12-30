package site

import (
	"encoding/json"
	"fmt"
	"html"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func renderFront(t *testing.T, pages ...Page) string {
	t.Helper()
	out, err := RenderFront(pages)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "ZgotmplZ") {
		t.Fatal("html/template refused a value")
	}
	return string(out)
}

func released(p Project, version string) Project {
	p.Identity.Source, p.Identity.Version, p.Identity.Release = model.Modrinth, version, version
	return p
}

func TestFrontPage(t *testing.T) {
	shared, pack := withKeys("Shared <1>", "modrinth s"), withKeys("Pack", "file p")
	shared.Description, shared.Links = "Both", []Link{{Label: labelModrinth, URL: "https://modrinth.com/mod/s"}}
	pack.Type = model.TypeResourcePack
	one, two := packOf("one", shared, withKeys("Only", "file o")), packOf("two", shared, pack)
	two.Summary = "Its summary"
	out := renderFront(t, one, two)
	contains(t, out,
		"2 packs with 3 projects.", "1 of 3 are in more than one pack.", generator, `data-lines="one two"`,
		`<a class="name" href="https://modrinth.com/mod/s" target="_blank">Shared &lt;1&gt;</a>`,
		`<a class="p-0" href="one/index.html#q=Shared%20%3C1%3E">ONE</a><a class="p-1" href="two/index.html#q=Shared%20%3C1%3E">TWO</a>`,
		`<a class="pill" href="two/index.html">TWO</a>`, `<span class="holds">1 mod, 1 resource pack</span><span>Its summary</span>`,
		`<span class="side">Resource pack</span>`, `id="with"`, `<i style="--m:var(--p-0)">`,
	)
	lacks(t, out, upLink, "data-copies", `class="letter"`)
	want := []string{"1.0", "1.21.1", "NeoForge 21.1.269"}
	if got := linesOf(t, out)[""]; len(got) != 2 || got[1].ID != "two" || got[1].CSS != "p-1" || !slices.Equal(got[0].Facts, want) {
		t.Fatalf("lines = %+v", got)
	}
	contains(t, renderFront(t, packOf("one"), packOf("two")), "These packs have no projects yet.", "No projects yet")
}

func TestFrontPageCompares(t *testing.T) {
	old, renamed := released(withKeys("Mod", "modrinth a", "file secret-1"), `1.0"`), withKeys("Mod", "modrinth a", "file secret-1")
	newer, unknown := released(withKeys("Mod", "modrinth a", "file secret-3"), "2.0"), withKeys("Mod", "modrinth a", "file secret-4")
	own, curse := withKeys("Bundled", "file secret-b"), withKeys("Curse", "curseforge c")
	out := renderFront(t, packOf("a", old, own), packOf("b", renamed, curse), packOf("c", newer), packOf("d", unknown))
	if strings.Contains(out, "secret") {
		t.Fatal("the page has hashes")
	}
	found := regexp.MustCompile(`data-copies="([^"]*)"`).FindStringSubmatch(out)
	if found == nil {
		t.Fatal("no copies")
	}
	var got map[string]copyView
	if err := json.Unmarshal([]byte(html.UnescapeString(found[1])), &got); err != nil {
		t.Fatal(err)
	}
	if a := got["a"]; a.Version != `1.0"` || !slices.Equal(a.Same, []int{1}) || !slices.Equal(a.Unclear, []int{3}) || a.At != 0 {
		t.Fatalf("a = %+v", a)
	}
	if c := got["c"]; !slices.Equal(c.Unclear, []int{1, 3}) || c.Same != nil {
		t.Fatalf("c = %+v", c)
	}
	contains(t, out, `data-from="own"`, `data-from="curseforge"`)
	// Mod IDs say for certain that two mods are not the same.
	lacks(t, renderFront(t, packOf("a", withKeys("A", "mod a")), packOf("b", withKeys("B", "mod b", "curseforge b"))), "data-from")
}

func TestFrontPageStops(t *testing.T) {
	var projects []Project
	for i := range 12 {
		p := withKeys(fmt.Sprintf("Wand %02d", i), fmt.Sprintf("modrinth w%d", i))
		p.Categories = []string{"magic"}
		if i%2 == 0 {
			p.Categories = []string{"storage"}
		}
		projects = append(projects, p)
	}
	out := renderFront(t, packOf("one", projects...), packOf("two", projects[0]))
	contains(t, out, `style="--ring:conic-gradient(var(--p-0) 0% 50%,var(--p-1) 50% 100%)"`, `data-mod="s0"`, `<span class="disc">+4</span>`,
		"Includes 6 magic and 6 storage mods")
	for i := range minLettered {
		projects = append(projects, withKeys(fmt.Sprintf("Alpha %d", i), fmt.Sprintf("modrinth a%d", i)))
	}
	contains(t, renderFront(t, packOf("one", projects...), packOf("two")), `<h3 tabindex="-1">A</h3>`, `<h3 tabindex="-1">W</h3>`)
}

func TestPacksWithTheSameNameCanBeToldApart(t *testing.T) {
	var pages []Page
	for _, x := range [][3]string{{"a", "Alone", "1"}, {"b", "Versions", "1"}, {"c", "Versions", "2"}, {"d", "Twins", "1"}, {"e", "Twins", "1"}, {"f", "Twins", "2"}} {
		p := pageWith()
		p.Slug, p.Name, p.Version = x[0], x[1], x[2]
		pages = append(pages, p)
	}
	if got := packLabels(pages); !slices.Equal(got, []string{"Alone", "Versions 1", "Versions 2", "Twins (d)", "Twins (e)", "Twins (f)"}) {
		t.Fatalf("labels = %q", got)
	}
}
