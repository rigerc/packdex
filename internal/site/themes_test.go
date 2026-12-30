package site

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func mod(name string, categories ...string) Project {
	var p Project
	p.Key, p.Name, p.Type, p.Side, p.Categories = name, name, model.TypeMod, model.SideBoth, categories
	return p
}

func needing(name string, needs ...int) Project {
	p := mod(name)
	p.Needs = needs
	return p
}

func lineNames(projects []Project, needs Needs) []string {
	var out []string
	for _, line := range needs.Lines {
		out = append(out, projects[line].Name)
	}
	return out
}

func groupOf(projects []Project, needs Needs, name string) string {
	at := slices.IndexFunc(projects, func(p Project) bool { return p.Name == name })
	need, ok := needs.Mods[at]
	switch {
	case !ok:
		return "not a mod"
	case need.Group == noLine:
		return ""
	default:
		return projects[need.Group].Name
	}
}

func TestAModIsListedUnderItsNearestLine(t *testing.T) {
	lib, pack := mod("Lib", categoryLibrary), needing("Pack", 0)
	pack.Type = model.TypeResourcePack
	projects := []Project{
		needing("Base"), lib, needing("Addon", 0, 1),
		needing("Extra 0", 2), needing("Extra 1", 2), needing("Extra 2", 2),
		needing("Plain", 0, 1), needing("Only lib", 1), needing("Alone", 9), pack,
	}
	needs := MapNeeds(projects)
	// Extra mods need Base through Addon. The resource pack does not count.
	if got := lineNames(projects, needs); !slices.Equal(got, []string{"Lib", "Base", "Addon"}) {
		t.Fatalf("lines = %v", got)
	}
	if needs.Mods[0].Dependents != 5 || needs.Mods[1].Dependents != 6 || needs.Mods[2].Dependents != 3 {
		t.Fatalf("needs = %+v", needs.Mods)
	}
	if n := needs.Mods[3]; !slices.Equal(n.Direct, []int{2}) || !slices.Equal(n.Indirect, []int{0, 1}) {
		t.Fatalf("extra = %+v", n)
	}
	for name, want := range map[string]string{
		"Base": "Base", "Addon": "Addon", "Extra 0": "Addon", "Only lib": "Lib", "Alone": "", "Pack": "not a mod",
		"Plain": "Base", // a real mod comes before a library
	} {
		if got := groupOf(projects, needs, name); got != want {
			t.Errorf("%s is under %q, want %q", name, got, want)
		}
	}
}

func TestEquallyNearLinesAndCircles(t *testing.T) {
	projects := []Project{
		needing("Big", 1), needing("Ring", 0), needing("Small"), needing("Both", 0, 2),
		needing("a", 0), needing("b", 2), needing("c", 2),
	}
	needs := MapNeeds(projects)
	if needs.Mods[0].Dependents != 3 || needs.Mods[2].Dependents != 3 || len(needs.Mods[0].Indirect) != 0 ||
		!slices.Equal(needs.Mods[0].Direct, []int{1}) {
		t.Fatalf("needs = %+v", needs.Mods)
	}
	if got := groupOf(projects, needs, "Both"); got != "Big" {
		t.Fatalf("Both is under %q", got)
	}
}

func TestRealModsGetLinesBeforeLibraries(t *testing.T) {
	var projects []Project
	var libraries []int
	for i := range maxNeedLines {
		libraries = append(libraries, i)
		projects = append(projects, mod(fmt.Sprintf("Lib %02d", i), categoryLibrary))
	}
	for i := range 4 {
		projects = append(projects, needing(fmt.Sprintf("User %d", i), libraries...))
	}
	base := len(projects)
	projects = append(projects, needing("Zed"), needing("Addon 0", base), needing("Addon 1", base), needing("Addon 2", base))
	lines := lineNames(projects, MapNeeds(projects))
	if len(lines) != maxNeedLines || lines[len(lines)-1] != "Zed" || lines[0] != "Lib 00" ||
		slices.Contains(lines, fmt.Sprintf("Lib %02d", maxNeedLines-1)) {
		t.Fatalf("lines = %v", lines)
	}
}

type themeNames struct {
	category string
	count    int
	mods     []string
}

func themesOf(projects []Project) []themeNames {
	var out []themeNames
	for _, theme := range MapThemes(projects, MapNeeds(projects)) {
		found := themeNames{category: theme.Category, count: theme.Count, mods: nil}
		for _, at := range theme.Mods {
			found.mods = append(found.mods, projects[at].Name)
		}
		out = append(out, found)
	}
	return out
}

func downloaded(p Project, downloads int64) Project {
	p.Downloads = downloads
	return p
}

func TestThemesShowTheModsThatDefineThem(t *testing.T) {
	projects := []Project{downloaded(mod("Base", "technology", categoryUtility), 1)}
	for i := range 3 {
		addon := mod(fmt.Sprintf("Addon %d", i), categoryLibrary)
		addon.Needs = []int{0}
		projects = append(projects, addon)
	}
	looks, shader := downloaded(mod("Looks", "technology"), 999), mod("Shader", "technology")
	looks.Side, shader.Type = model.SideClient, model.TypeShader
	projects = append(projects,
		downloaded(mod("Known", "technology"), 50), downloaded(mod("Better known", "technology"), 60),
		downloaded(mod("Helper", "technology", categoryUtility), 900), looks,
		downloaded(mod("Engine", "technology", "optimization"), 999), shader,
	)
	// A mod that others are built on comes first and utilities last. The count
	// still includes every mod.
	want := []themeNames{{category: "technology", count: 6, mods: []string{"Base", "Better known", "Known", "Helper"}}}
	if got := themesOf(projects); !reflect.DeepEqual(got, want) {
		t.Fatalf("themes = %+v", got)
	}
}

func TestSmallAndPlainThemesAreLeftOut(t *testing.T) {
	var projects []Project
	for i := range 5 {
		looks := mod(fmt.Sprintf("Looks %d", i), "decoration")
		looks.Side = model.SideClient
		projects = append(projects, looks, mod(fmt.Sprintf("Tool %d", i), categoryUtility, "management"))
	}
	projects = append(projects, mod("One", "magic"), mod("Two", "magic"))
	if got := themesOf(projects); got != nil {
		t.Fatalf("themes = %+v", got)
	}
}

func TestOneSeriesDoesNotFillATheme(t *testing.T) {
	var projects []Project
	for i := range 9 {
		projects = append(projects, downloaded(mod(fmt.Sprintf("YUNG's %d", i), "worldgen"), int64(100-i)))
	}
	projects = append(projects, mod("Other", "worldgen"))
	got := themesOf(projects)
	if len(got) != 1 || got[0].count != 10 || len(got[0].mods) != maxStops ||
		!slices.Equal(got[0].mods[:4], []string{"YUNG's 0", "YUNG's 1", "Other", "YUNG's 2"}) {
		t.Fatalf("themes = %+v", got)
	}
}

func TestOnlyTheBiggestThemes(t *testing.T) {
	var projects []Project
	for i := range maxThemes + 1 {
		for n := range minTheme + i {
			projects = append(projects, mod(fmt.Sprintf("M %d %d", i, n), fmt.Sprintf("c%d", i)))
		}
	}
	got := themesOf(projects)
	if len(got) != maxThemes || got[0].category != fmt.Sprintf("c%d", maxThemes) || got[maxThemes-1].category != "c1" {
		t.Fatalf("themes = %+v", got)
	}
}
