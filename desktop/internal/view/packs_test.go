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
	for want, p := range map[string]library.PackInfo{
		"Error":            {Err: errors.New("no")},
		"Not locked yet":   {},
		"Lock out of date": {Overview: app.OverviewResult{HasLock: true, Stale: true}},
		"Ready":            {Overview: app.OverviewResult{HasLock: true}},
	} {
		tone, got := packState(p)
		if got != want || (tone == kit.Good) != (want == "Ready") {
			t.Errorf("%q in tone %d, want %q", got, tone, want)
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
