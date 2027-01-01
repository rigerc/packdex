package view

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/rigerc/packdex/internal/app"

	"github.com/rigerc/packdex/desktop/internal/library"
	"github.com/rigerc/packdex/desktop/internal/view/kit"
)

func TestNaturalCompare(t *testing.T) {
	for _, c := range []struct {
		x, y string
		want int
	}{
		{"1.9", "1.21", -1},
		{"1.21.1", "1.21", 1},
		{"1.21.1", "1.21.1", 0},
		{"alpha", "Beta", -1},
		{"Pack 2", "pack 10", -1},
		{"007", "7", 0},
		{"", "a", -1},
	} {
		if got := naturalCompare(c.x, c.y); got != c.want {
			t.Errorf("%q and %q: %d, want %d", c.x, c.y, got, c.want)
		}
		if got := naturalCompare(c.y, c.x); got != -c.want {
			t.Errorf("%q and %q: %d, want %d", c.y, c.x, got, -c.want)
		}
	}
}

func TestPackState(t *testing.T) {
	good := library.PackInfo{Overview: app.OverviewResult{HasLock: true}}
	stale := library.PackInfo{Overview: app.OverviewResult{HasLock: true, Stale: true}}
	for _, c := range []struct {
		pack             library.PackInfo
		running, crashed bool
		want             string
		tone             kit.Tone
	}{
		{library.PackInfo{Err: errors.New("no")}, false, true, "Error", kit.Bad},
		{library.PackInfo{}, false, false, "Not locked yet", kit.Attention},
		{stale, false, false, "Lock out of date", kit.Attention},
		{stale, false, true, "Crashed", kit.Bad},
		{good, false, true, "Crashed", kit.Bad},
		{good, true, true, "Running", kit.Active},
		{good, false, false, "Ready", kit.Good},
	} {
		if tone, got := packState(c.pack, c.running, c.crashed); got != c.want || tone != c.tone {
			t.Errorf("%+v: %q in tone %d, want %q in %d", c, got, tone, c.want, c.tone)
		}
	}
}

// rowNames are the rows of the table of packs, from the top.
func rowNames(tt *ui.Tester) []string {
	var rows []ui.AccessInfo
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleRow && !strings.HasPrefix(a.Name, "Name ") {
			rows = append(rows, a)
		}
	}
	slices.SortFunc(rows, func(x, y ui.AccessInfo) int { return int(x.Bounds.Y - y.Bounds.Y) })
	names := make([]string, 0, len(rows))
	for _, r := range rows {
		names = append(names, r.Name)
	}
	return names
}

func TestTableOfPacksSorts(t *testing.T) {
	w := newSweep(t, scene{name: "", fixture: "library", open: nil}, 1)
	w.click("Table")
	w.wait("Status")
	if got := rowNames(w.tt); !slices.IsSortedFunc(got, naturalCompare) || len(got) != 6 {
		t.Errorf("at first %q", got)
	}
	w.click("Mods")
	w.click("Mods")
	if got := rowNames(w.tt); len(got) != 6 || got[3] != "Vanilla Plus Lite" {
		t.Errorf("most mods first: %q", got)
	}
}

func TestTheWayPacksShowIsKept(t *testing.T) {
	w := newSweep(t, scene{name: "", fixture: "library", open: nil}, 1)
	if w.tt.HasText("Status") {
		t.Fatal("the table shows first")
	}
	w.click("Table")
	w.wait("Status")
	w.app.Library.RefreshAllSync()
	w.settle()
	if !w.tt.HasText("Status") {
		t.Error("a refresh went back to the cards")
	}
	w.click("Cards")
	if w.tt.HasText("Status") {
		t.Error("the table stayed")
	}
}

func TestCardOpensItsPack(t *testing.T) {
	w := newSweep(t, scene{name: "", fixture: "library", open: nil}, 1)
	card, ok := w.tt.AccessByRole(ui.RoleButton, "Open Skyward Reborn")
	if !ok {
		t.Fatalf("no card: %q", w.tt.Texts())
	}
	w.tt.ClickAt(middle(card.Bounds))
	w.settle()
	if got := w.v.Nav.Peek(); !strings.HasSuffix(got, "skyward") {
		t.Errorf("opened %q", got)
	}
}

func TestPackThatCannotBeReadShowsItsError(t *testing.T) {
	w := newSweep(t, scene{name: "", fixture: "library", open: nil}, 1)
	w.click("Show error")
	if got := w.v.Nav.Peek(); !strings.HasSuffix(got, "broken") {
		t.Fatalf("opened %q", got)
	}
	w.wait("unknown field")
	if w.tt.HasText("Add…") || w.tt.HasText("Play") {
		t.Errorf("it can be changed or played: %q", w.tt.Texts())
	}
	if n := len(w.app.Tasks.Snapshots()); n != 0 {
		t.Errorf("%d tasks started", n)
	}
}

func TestFindPacks(t *testing.T) {
	packs := []library.PackInfo{
		{Dir: "/a", Overview: app.OverviewResult{Name: "Cobblestone Frontier", Minecraft: "1.21.1"}},
		{Dir: "/b", Overview: app.OverviewResult{Name: "Skyward", Minecraft: "1.20.1"}},
	}
	for query, want := range map[string]int{"": 2, "  ": 2, "FRONT": 1, "1.2": 2, "skyward 1.20": 1, "skyward 1.21": 0} {
		if got := findPacks(packs, query); len(got) != want {
			t.Errorf("%q finds %d packs, want %d", query, len(got), want)
		}
	}
}

func TestLibrarySearch(t *testing.T) {
	w := newSweep(t, scene{name: "", fixture: "library", open: nil}, 1)
	if err := w.tt.Focus("Search packs"); err != nil {
		t.Fatal(err)
	}
	w.tt.Type("no such pack")
	w.wait("Show all packs")
	w.click("Show all packs")
	if _, ok := w.tt.AccessByRole(ui.RoleButton, "Open Skyward Reborn"); !ok {
		t.Error("the packs did not come back")
	}
}
