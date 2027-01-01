package view

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"

	"github.com/rigerc/packdex/desktop/internal/library"
)

func someEntries() []app.ListEntry {
	return []app.ListEntry{
		{Key: "waystones", Name: "Waystones", Type: model.TypeMod, Source: model.Modrinth, Locked: true},
		{Key: "balm", Name: "Balm", Type: model.TypeMod, Source: model.CurseForge, Locked: true, Dependency: true},
		{Key: "faithful", Name: "faithful 32x", Type: model.TypeResourcePack, Source: model.Modrinth, Locked: true},
		{Key: "create", Type: model.TypeMod, Source: model.GitHub, Side: model.SideClient, Optional: true},
	}
}

func keysOf(entries []app.ListEntry) []string {
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.Key)
	}
	return out
}

func TestOrderEntries(t *testing.T) {
	for order, want := range map[string][]string{
		byName:       {"balm", "create", "faithful", "waystones"},
		byType:       {"balm", "create", "waystones", "faithful"},
		byAddedFirst: {"create", "faithful", "waystones", "balm"},
	} {
		if got := keysOf(orderEntries(someEntries(), order)); !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", order, got, want)
		}
	}
}

func TestFilterEntries(t *testing.T) {
	for _, c := range []struct {
		query string
		typ   model.Type
		want  []string
	}{
		{"", "", []string{"waystones", "balm", "faithful", "create"}},
		{"", model.TypeResourcePack, []string{"faithful"}},
		{"", model.TypeShader, []string{}},
		{"  32X modrinth ", "", []string{"faithful"}},
		{"balm modrinth", "", []string{}},
		{"a", model.TypeMod, []string{"waystones", "balm", "create"}},
	} {
		if got := keysOf(filterEntries(someEntries(), c.query, c.typ)); !slices.Equal(got, c.want) {
			t.Errorf("%q of %q: %q, want %q", c.query, c.typ, got, c.want)
		}
	}
}

func TestFindEntry(t *testing.T) {
	if e, ok := findEntry(someEntries(), "balm"); !ok || e.Name != "Balm" {
		t.Errorf("balm: %+v %v", e, ok)
	}
	for _, key := range []string{"", "none"} {
		if _, ok := findEntry(someEntries(), key); ok {
			t.Errorf("found %q", key)
		}
	}
}

func TestEntryLineAndBadges(t *testing.T) {
	create := someEntries()[3]
	if got := entryLine(create); got != "Mod · GitHub · Client only" {
		t.Errorf("line = %q", got)
	}
	create.Pin = "6.0.4"
	var got []string
	for _, b := range entryBadges(create) {
		got = append(got, b.text)
	}
	if want := []string{"Not locked yet", "Pinned", "Optional"}; !slices.Equal(got, want) {
		t.Errorf("badges = %q, want %q", got, want)
	}
}

func TestReasonLine(t *testing.T) {
	for want, r := range map[string]app.WhyResult{
		"You added this":               {Requested: true},
		"Nothing in the pack needs it": {},
		"Needed by JADE, WAYSTONES":    {Paths: [][]string{{"jade", "balm"}, {"pack", "waystones", "balm"}, {"other", "jade", "balm"}}},
	} {
		if got := reasonLine(r, strings.ToUpper); got != want {
			t.Errorf("%+v: %q, want %q", r, got, want)
		}
	}
}

func TestListOfAPackFiltersSortsAndComesBack(t *testing.T) {
	w := newSweep(t, scene{name: "", fixture: "pack", open: nil}, 1)
	w.wait("10 entries")
	w.click("Shaders")
	w.wait("1 of 10 entries")
	if w.tt.HasText("Sodium") || !w.tt.HasText("Complementary Shaders") {
		t.Errorf("shaders: %q", w.tt.Texts())
	}
	if err := w.tt.Focus("Filter entries"); err != nil {
		t.Fatal(err)
	}
	w.tt.Type("zzz")
	w.wait("Nothing matches “zzz”.")
	w.click("Show everything")
	w.wait("10 entries")
	top := func(name string) float32 {
		r, ok := w.tt.Find(name)
		if !ok {
			t.Fatalf("no %q: %q", name, w.tt.Texts())
		}
		return r.Y
	}
	if top("Balm") > top("Create") {
		t.Error("not by name at first")
	}
	w.choose("Sort", "By what you added")
	w.wait("Sorted by what you added ▾")
	if top("Balm") < top("Create") {
		t.Error("a dependency is before what the user added")
	}
}

func TestNewNameShowsInTheBanner(t *testing.T) {
	w := newSweep(t, scene{name: "", fixture: "pack", open: nil}, 1)
	ov := w.app.Library.Packs.Peek()[slices.IndexFunc(w.app.Library.Packs.Peek(), func(p library.PackInfo) bool { return p.Dir == w.v.Nav.Peek() })].Overview
	ov.Name = "Renamed"
	w.app.Engine.SetOverview(w.v.Nav.Peek(), ov)
	w.app.Library.RefreshPackSync(w.v.Nav.Peek())
	w.settle()
	if r, ok := w.tt.AccessByRole(ui.RoleHeading, "Renamed"); !ok {
		t.Errorf("no banner: %+v %q", r, w.tt.Texts())
	}
}

func TestNarrowWindowShowsDetailsOnlyOfAChoice(t *testing.T) {
	w := newSweep(t, scene{name: "", fixture: "pack", open: nil}, 1)
	w.tt.Resize(860, 560)
	w.settle()
	shownDetails := func() bool {
		r, ok := w.tt.AccessByRole(ui.RoleScroll, "Details")
		return ok && r.Bounds.H > 0
	}
	if shownDetails() {
		t.Error("details of nothing take room from the list")
	}
	// The lowest row that shows is still there when the details open below it.
	w.click("Faithful 32x")
	if !shownDetails() {
		t.Fatal("no details of the choice")
	}
	w.settle()
	list, _ := w.tt.AccessByRole(ui.RoleList, "Content")
	row, ok := w.tt.AccessByRole(ui.RoleListItem, "Faithful 32x")
	if !ok || row.Bounds.Y+row.Bounds.H > list.Bounds.Y+list.Bounds.H+1 || row.Bounds.H < 30 {
		t.Errorf("the chosen row is at %+v in the list at %+v", row.Bounds, list.Bounds)
	}
	w.click("Close details")
	if shownDetails() {
		t.Error("the details stay after Close")
	}
}
