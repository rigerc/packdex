package view

import (
	"context"
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/rigerc/packdex/internal/app"

	"github.com/rigerc/packdex/desktop/internal/tasks"
	"github.com/rigerc/packdex/desktop/internal/view/kit"
)

// sceneNamed is a scene of the layout sweep.
func sceneNamed(t *testing.T, name string) scene {
	t.Helper()
	for _, sc := range scenes() {
		if sc.name == name {
			return sc
		}
	}
	t.Fatalf("no scene %q", name)
	return scene{}
}

func (w *sweep) bounds(role ui.AccessRole, name string) ui.Rect {
	w.t.Helper()
	a, ok := w.tt.AccessByRole(role, name)
	if !ok {
		w.t.Fatalf("no %v %q", role, name)
	}
	return a.UnclippedBounds
}

// Green is for what acts: on a green row, Play could not be seen.
func TestChosenPackIsNeutral(t *testing.T) {
	w := newSweep(t, sceneNamed(t, "all packs, one selected"), 1)
	w.tt.SetDark(true)
	w.settle()
	row := w.bounds(ui.RoleRow, "Skyward Reborn")
	got := w.tt.Image().RGBAAt(int(row.X)+4, int(row.Y)+4)
	if want := kit.Dark().SurfacePressed; got.R != want.R || got.G != want.G || got.B != want.B {
		t.Errorf("ground of the chosen row = %v, want %v", got, want)
	}
}

func TestPlayShowsInTheTableWithLargeText(t *testing.T) {
	w := newSweep(t, sceneNamed(t, "all packs, as a table"), 1.5)
	w.tt.Resize(860, 560)
	w.settle()
	if b := w.bounds(ui.RoleMenuButton, "More"); b.X+b.W > 860 {
		t.Errorf("More ends at %.0f, past the window", b.X+b.W)
	}
}

func TestButtonsOfUpdateStayTogetherWithLargeText(t *testing.T) {
	w := newSweep(t, sceneNamed(t, "update"), 1.5)
	w.tt.Resize(860, 560)
	w.settle()
	closing, update := w.bounds(ui.RoleButton, "Close"), w.bounds(ui.RoleButton, "Update 3")
	if closing.Y != update.Y || update.X < closing.X {
		t.Errorf("Close at %v, Update at %v", closing, update)
	}
}

// Results of an earlier search would be added as the type that is chosen now.
func TestFailedSearchTakesTheOldResultsAway(t *testing.T) {
	w := newSweep(t, sceneNamed(t, "add"), 1)
	w.app.Engine.SearchFn = func(context.Context, string, app.SearchOptions) (app.SearchResult, error) {
		return app.SearchResult{}, errors.New("no connection")
	}
	button := w.bounds(ui.RoleButton, "Search") // the field has the same name
	w.tt.ClickAt(ui.Point{X: button.X + button.W/2, Y: button.Y + button.H/2})
	w.wait("no connection")
	if w.tt.HasText("98.0M downloads") {
		t.Error("the old results are still there")
	}
}

func TestTasksLine(t *testing.T) {
	of := func(states ...tasks.Status) []tasks.View {
		var out []tasks.View
		for _, s := range states {
			out = append(out, tasks.View{Status: s})
		}
		return out
	}
	for want, all := range map[string][]tasks.View{
		"0 tasks":                       of(),
		"1 task":                        of(tasks.StatusFailed),
		"2 tasks":                       of(tasks.StatusSucceeded, tasks.StatusCancelled),
		"1 waiting, 1 total":            of(tasks.StatusWaiting),
		"1 running, 1 waiting, 3 total": of(tasks.StatusRunning, tasks.StatusWaiting, tasks.StatusSucceeded),
	} {
		if got := tasksLine(all); got != want {
			t.Errorf("tasksLine = %q, want %q", got, want)
		}
	}
}

// The logo is in its own colors, which an icon would not keep.
func TestNewUserSeesTheLogo(t *testing.T) {
	w := newSweep(t, scene{name: "", fixture: "empty", open: nil}, 1)
	w.wait("packdex")
	w.settle()
	title := w.bounds(ui.RoleHeading, "Add your first pack")
	// The left face of the cube, above the title.
	got := w.tt.Image().RGBAAt(int(title.X+title.W/2)-10, int(title.Y)-8-64+39)
	if got.R != 0x47 || got.G != 0xd6 || got.B != 0xc0 {
		t.Errorf("color over the title = %v, want the cube", got)
	}
}
