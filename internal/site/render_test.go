package site

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func pageWith(projects ...Project) Page {
	return Page{
		Slug: "demo", Name: "Demo", Version: "1.0", Summary: "", Minecraft: "1.21.1", Loader: model.Loader{Name: "neoforge", Version: "21.1.269"},
		Memory: 0, Settings: nil, Projects: projects, Configs: nil, Others: nil, Unnamed: 0,
	}
}

func render(t *testing.T, p Page) string {
	t.Helper()
	out, err := Render(p, false)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, []byte("ZgotmplZ")) {
		t.Fatal("html/template refused a value")
	}
	return string(out)
}

func contains(t *testing.T, page string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(page, part) {
			t.Errorf("the page lacks %s", part)
		}
	}
}

func lacks(t *testing.T, page string, parts ...string) {
	t.Helper()
	// The script and the styles mention what the page may have.
	_, page, _ = strings.Cut(page, "<body>")
	page, _, _ = strings.Cut(page, `<script type="application/json"`)
	for _, part := range parts {
		if strings.Contains(page, part) {
			t.Errorf("the page has %s", part)
		}
	}
}

func linesOf(t *testing.T, page string) map[string][]lineView {
	t.Helper()
	found := regexp.MustCompile(`(?s)<script type="application/json" id="lines">(.*?)</script>`).FindStringSubmatch(page)
	if found == nil {
		t.Fatal("no lines")
	}
	var out map[string][]lineView
	if err := json.Unmarshal([]byte(found[1]), &out); err != nil {
		t.Fatalf("%v in %s", err, found[1])
	}
	return out
}

func TestRenderRow(t *testing.T) {
	p := mod("Just Enough Items (JEI)", "utility", "magic")
	p.Key, p.Description, p.IconURL, p.Side, p.Optional = "jei", "Shows items", "https://cdn.test/i.png", model.SideClient, true
	p.Links = []Link{{Label: labelModrinth, URL: "https://modrinth.com/mod/jei"}, {Label: labelGitHub, URL: "https://github.com/a/b"}}
	p.Downloads = 987654
	page := render(t, pageWith(p, mod("Bare")))
	contains(t, page,
		`<a class="name" href="https://modrinth.com/mod/jei">Just Enough Items (JEI)</a><p class="desc"><b>Optional.</b> Shows items</p>`,
		`JE<img src="https://cdn.test/i.png" alt="" loading="lazy">`, `data-side="CLIENT"`, `data-lines="magic utility"`,
		`<span class="vh">Needed on: </span>Client</span>`, `<span class="vh">Needed on: Both</span></span>`,
		`<a href="https://github.com/a/b" aria-label="Just Enough Items (JEI) on GitHub">GitHub</a>`,
		`<span class="name">Bare</span><p class="desc none">No description available</p>`, `<span class="nolink">No page</span>`,
		`<title>Demo, a Minecraft 1.21.1 modpack</title>`, `Version 1.0, Minecraft 1.21.1, NeoForge 21.1.269<span class="where">, Modrinth and GitHub</span>`,
		`<p class="summary">2 mods.</p>`, `placeholder="Search 2 projects"`, generator,
	)
	lacks(t, page, "987654", `class="tabs"`, `id="network"`, `id="unknown"`, `class="tagline"`)
}

func TestRenderEscapes(t *testing.T) {
	p := mod(`</script><b>"x"</b>`, `a"><i>`)
	p.Description = "<img src=x onerror=alert(1)>"
	page := pageWith(p)
	page.Name, page.Summary = "</title><script>alert(1)</script>", `"><script>alert(2)</script>`
	page.Configs = []ConfigGroup{{Project: 0, Label: p.Name, Files: []ConfigFile{
		{Path: "config/<u>.toml", Side: model.SideBoth, Settings: "a = '</pre><script>alert(3)</script>'", Long: false},
	}}}
	page.Others = []FolderGroup{{Folder: "kubejs", Files: []string{"<u>.js"}}}
	out := render(t, page)
	lacks(t, out, "<script>alert", "<img src=x", "<b>\"x\"", "<u>", `a"><i>`)
	if strings.Count(out, "</script>") != 3 {
		t.Fatalf("%d scripts end", strings.Count(out, "</script>"))
	}
	if got := linesOf(t, out)[""]; len(got) != 1 || got[0].ID != "a---i-" || got[0].CSS != "k-other" {
		t.Fatalf("lines = %+v", got)
	}
}

func TestRenderThemes(t *testing.T) {
	var projects []Project
	for i := range 10 {
		p := mod(fmt.Sprintf("Wand%d - of magic", i), "magic")
		if i < 3 {
			p.Categories = []string{"magic", "storage", "utility"}
		}
		projects = append(projects, p)
	}
	projects[0].Links = []Link{{Label: labelModrinth, URL: "https://modrinth.com/mod/w"}}
	page := pageWith(projects...)
	out := render(t, page)
	contains(t, out,
		"The biggest themes are magic and storage.", `data-choose="magic" disabled>Magic <span class="n">10</span>`,
		`style="--ring:conic-gradient(var(--k-magic) 0% 50%,var(--k-storage) 50% 100%)"`, `<i style="--m:var(--k-magic)">`,
		`<a class="stop" href="https://modrinth.com/mod/w" data-mod="Wand0 - of magic">`, `<span class="stop-name">Wand1</span>`,
		`<span class="disc">+2</span>`,
	)
	page.Summary = "About wands."
	out = render(t, page)
	contains(t, out, `<p class="tagline">About wands.</p>`, `<meta name="description" content="About wands.">`)
	lacks(t, out, "biggest")
	contains(t, render(t, pageWith(projects[3:]...)), "The biggest theme is magic.")
}

func TestRenderNeeds(t *testing.T) {
	out := render(t, pageWith(needing("base"), needing("a", 0), needing("b", 0), needing("c", 1, 2)))
	contains(t, out,
		`data-id="base" data-under="base"`, `data-needs="a b base" data-under="base"`,
		`<p class="needs"><span>Needs <a>a</a>, <a>b</a></span></p>`, `<a class="by">Needed by 3 mods</a>`, `data-view="needs"`,
		"Dependencies are those",
	)
	if got := linesOf(t, out)["needs"]; len(got) != 1 || got[0].ID != "base" || got[0].Label != "base" || got[0].CSS != "k-technology" {
		t.Fatalf("lines = %+v", got)
	}
	// Without a mod that enough others need, there is nothing to group by.
	lacks(t, render(t, pageWith(needing("base"), needing("a", 0))), `data-view="needs"`, "data-needs=", "Needed by", "Dependencies are")
}

func TestRenderSectionsAndConfigs(t *testing.T) {
	pack, shader := mod("Pack", "magic"), mod("Shader")
	pack.Type, shader.Type = model.TypeResourcePack, model.TypeShader
	page := pageWith(mod("Mod"), pack, shader)
	page.Unnamed = 2
	page.Configs = []ConfigGroup{
		{Project: 0, Label: "Mod", Files: []ConfigFile{
			{Path: "config/mod.toml", Side: model.SideClient, Settings: "a = 1", Long: false},
			{Path: "config/mod.toml", Side: model.SideServer, Settings: "", Long: true},
		}},
		{Project: noProject, Label: "Not matched to a mod", Files: []ConfigFile{{Path: "config/x", Side: model.SideBoth, Settings: "", Long: false}}},
	}
	page.Others = []FolderGroup{
		{Folder: "", Files: []string{"ops"}},
		{Folder: "kubejs", Files: []string{"few/a", "few/b", "many/a", "many/b", "many/c", "x.toml"}},
	}
	out := render(t, page)
	contains(t, out,
		`data-tab="mod" aria-pressed="true">Mods <span class="n">1</span>`, `data-tab="resourcepack" aria-pressed="false">Resource packs`,
		`data-tab="shader"`, `data-tab="config" aria-pressed="false">Config files <span class="n">3</span>`,
		`Other files <span class="n">7</span>`, `id="configured"`,
		`<h3>Mod <span class="n">2</span></h3><ul class="settings">`,
		`<li data-item data-counted data-side="CLIENT" data-title="Mod config/mod.toml"><details><summary>config/mod.toml <span class="mark">Client</span></summary><pre tabindex="0">a = 1</pre></details></li>`,
		`data-side="SERVER" data-title="Mod config/mod.toml"><p>config/mod.toml <span class="mark">Server</span> <span class="mark">Too long to show</span></p></li>`,
		`data-side="BOTH" data-title="config/x"><p>config/x</p></li>`,
		`href="#tab=config&amp;q=Mod" target="_self" aria-label="2 config files for Mod">2 config files</a>`,
		`<h3>Game folder <span class="n">1</span></h3><ul><li data-item data-counted>ops</li></ul>`,
		`<li data-item data-counted>few/b</li><li data-item data-counted>x.toml</li></ul><div class="folders">`,
		`<h4>many <span class="n">3</span></h4><ul><li data-item data-counted><span class="vh">many/</span>a</li>`,
		"2 more files could not be identified.", `<p id="unknown" hidden>2 files have no name`,
	)
	page.Unnamed = 1
	contains(t, render(t, page), "1 more file could not be identified.", "1 file has no name")
	if strings.Count(out, "data-lines=") != 1 {
		t.Error("only mods have lines")
	}
	page.Configs = page.Configs[1:]
	lacks(t, render(t, page), `id="configured"`, `class="configured"`)
	contains(t, render(t, pageWith()), "This pack has no projects yet.")
}

func TestLongListsHaveLetters(t *testing.T) {
	projects := []Project{mod("3 Bears")}
	for i := range minLettered {
		projects = append(projects, mod(fmt.Sprintf("Alpha %02d", i)))
	}
	projects = append(projects, mod("Beta"), mod("Zed"), mod("Éclair"))
	out := render(t, pageWith(projects...))
	contains(t, out, `<h3 tabindex="-1">#</h3><p class="note">No mark: needed on both</p>`, `<h3 tabindex="-1">A</h3></li>`, `<h3 tabindex="-1">Other</h3>`)
	if got := strings.Count(out, `<li class="letter">`); got != 5 {
		t.Errorf("%d letters", got)
	}
	lacks(t, render(t, pageWith(projects[:minLettered-1]...)), `class="letter"`)
}

func TestNames(t *testing.T) {
	for name, want := range map[string]string{
		"Just Enough Items (JEI)": "Just Enough Items", "Sodium - Lights": "Sodium", "A-B": "A-B", "X [Fork]": "X", " (odd)": " (odd)",
		"Create": "Create", "Mod – Extra": "Mod",
	} {
		if got := shortName(name); got != want {
			t.Errorf("shortName(%q) = %q", name, got)
		}
	}
	for name, want := range map[string]string{"": "?", "x": "X", "Create": "CR", "éa": "ÉA", "Farmer's Delight": "FS", "a b": "AB"} {
		if got := iconOf(mod(name)).Initials; got != want {
			t.Errorf("initials of %q = %q", name, got)
		}
	}
	for slug, want := range map[string]string{"game-mechanics": "Game mechanics", "food": "Food", "--": "Other"} {
		if got := categoryLabel(slug); got != want {
			t.Errorf("categoryLabel(%q) = %q", slug, got)
		}
	}
	if got := inARow([]string{"a", "b", "c"}); got != "a, b and c" {
		t.Errorf("inARow = %q", got)
	}
}

// luminance and contrast follow WCAG 2.
func luminance(t *testing.T, color string) float64 {
	t.Helper()
	sum := 0.0
	for i, weight := range []float64{0.2126, 0.7152, 0.0722} {
		n, err := strconv.ParseUint(color[1+2*i:3+2*i], 16, 8)
		if err != nil {
			t.Fatal(err)
		}
		c := float64(n) / 255
		if c <= 0.04045 {
			c /= 12.92
		} else {
			c = math.Pow((c+0.055)/1.055, 2.4)
		}
		sum += weight * c
	}
	return sum
}

func contrast(t *testing.T, a, b string) float64 {
	t.Helper()
	x, y := luminance(t, a), luminance(t, b)
	return (math.Max(x, y) + 0.05) / (math.Min(x, y) + 0.05)
}

func TestLineColorsAreReadable(t *testing.T) {
	for _, c := range append(categoryColors(), packColors()...) {
		// The deep colour is on white and under white text, the bright one on
		// midnight and under dark text.
		for _, pair := range [][2]string{{c.light, "#ffffff"}, {c.dark, "#0a1a4a"}, {c.dark, "#0a0f24"}} {
			if got := contrast(t, pair[0], pair[1]); got < 4.5 {
				t.Errorf("%s: %s on %s has %.2f", c.name, pair[0], pair[1], got)
			}
		}
	}
	seen := map[string]bool{}
	for _, name := range needColors() {
		if classOf(name) != "k-"+name || seen[name] {
			t.Errorf("need colour %s is unknown or used twice", name)
		}
		seen[name] = true
	}
	if len(seen) != maxNeedLines {
		t.Errorf("%d colours for %d lines", len(seen), maxNeedLines)
	}
}
