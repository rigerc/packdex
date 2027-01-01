package view

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/rigerc/packdex/internal/app"

	"github.com/rigerc/packdex/desktop/internal/fixture"
)

// The layout sweep opens every screen and dialog at the sizes the window can
// have, and looks for controls that a user cannot name or cannot get to. It does
// not see text that is cut off; that takes a look at a screenshot.

// knownLayoutProblems are the findings of the sweep that are not fixed yet, as it
// prints them, each with the reason it is here. One that the sweep no longer
// finds fails the test too, so that the list only has what is wrong today.
var knownLayoutProblems = map[string]string{}

// sweepSizes are the sizes of the window: the smallest it has, the one it opens
// at, and a large one.
var sweepSizes = [][2]float32{{860, 560}, {1100, 720}, {1600, 900}}

// scene is a screen of a fixture and how to get there. It is opened in a large
// window, which is then made smaller, so that a problem of one screen does not
// hide the next.
type scene struct {
	name    string
	fixture string
	open    func(*sweep)
}

// sweep drives the view of a fixture.
type sweep struct {
	t   *testing.T
	app *fixture.App
	v   *App
	tt  *ui.Tester
}

func scenes() []scene {
	dialog := func(button, text string) func(*sweep) {
		return func(w *sweep) { w.click(button); w.wait(text) }
	}
	choose := func(menu, item, text string) func(*sweep) {
		return func(w *sweep) { w.choose(menu, item); w.wait(text) }
	}
	entry := func(name string, then func(*sweep)) func(*sweep) {
		return func(w *sweep) {
			w.click(name)
			w.wait("All details")
			if then != nil {
				then(w)
			}
		}
	}
	return []scene{
		{"no folders", "empty", nil},
		{"all packs", "library", nil},
		{"all packs, none found", "library", func(w *sweep) { w.v.packQuery.Set("no such pack"); w.wait("Show all packs") }},
		{"all packs, as a table", "library", func(w *sweep) { w.click("Table"); w.wait("Status") }},
		{"all packs, one selected", "library", func(w *sweep) {
			w.click("Table")
			w.wait("Status")
			// The second "Skyward Reborn" is the row; the first is in the sidebar.
			r, ok := w.tt.AccessByRole(ui.RoleRow, "Skyward Reborn")
			if !ok {
				w.t.Fatalf("no row; texts %q", w.tt.Texts())
			}
			w.tt.ClickAt(ui.Point{X: r.Bounds.X + 20, Y: r.Bounds.Y + r.Bounds.H/2})
		}},
		{"all packs, the keys on the cards", "library", func(w *sweep) {
			if err := w.tt.Focus("Add folder…"); err != nil {
				w.t.Fatal(err)
			}
			w.tt.Key(0, ui.KeyTab)
		}},
		{"all packs, a card chosen", "library", func(w *sweep) {
			if err := w.tt.Focus("Add folder…"); err != nil {
				w.t.Fatal(err)
			}
			w.tt.Key(0, ui.KeyTab)
			w.tt.Key(0, ui.KeyRight)
			w.tt.Key(0, ui.KeyRight)
		}},
		{"all packs, a problem", "library", func(w *sweep) { w.v.showError(errFor("config.toml cannot be read")); w.wait("Dismiss") }},
		{"library folders", "library", dialog("Folders…", "Library folders")},
		{"pack", "pack", nil},
		{"pack, an entry", "pack", entry("Sodium", nil)},
		{"pack, some selected", "pack", func(w *sweep) {
			w.click("Sodium")
			w.wait("1 entry selected")
			w.click("Lithium")
			w.wait("2 entries selected")
		}},
		{"pack, a dependency", "pack", entry("Balm", nil)},
		{"pack, all details", "pack", entry("Balm", func(w *sweep) { w.click("All details"); w.wait("On the other platform") })},
		{"pack, nothing matches", "pack", func(w *sweep) {
			if err := w.tt.Focus("Filter entries"); err != nil {
				w.t.Fatal(err)
			}
			w.tt.Type("no such entry")
			w.settle()
		}},
		{"pack that cannot be read", "broken-pack", nil},
		{"pack, busy", "busy", nil},
		{"pack, a task failed", "failed-task", nil},
		{"activity, nothing", "pack", func(w *sweep) { w.v.Nav.Set("activity") }},
		{"activity, busy", "busy", func(w *sweep) { w.v.Nav.Set("activity"); w.wait("Running") }},
		{"activity, a task failed", "failed-task", func(w *sweep) { w.v.Nav.Set("activity"); w.wait("Failed") }},
		{"game, never played", "pack", dialog("Game", "Not running")},
		{"pack, its game crashed", "crashed-game", func(w *sweep) { w.wait("See why") }},
		{"all packs, one crashed", "crashed-game", func(w *sweep) { w.v.Nav.Set("all"); w.wait("Crashed") }},
		{"game, crashed", "crashed-game", dialog("Game", "Flywheel")},
		{"game, running", "running-game", dialog("Game", "The game is running")},
		{"all packs, one plays", "running-game", func(w *sweep) { w.v.Nav.Set("all"); w.wait("Running") }},
		{"add", "pack", dialog("Add…", "98.0M downloads")},
		{"add, chosen", "pack", func(w *sweep) {
			w.click("Add…")
			w.wait("98.0M downloads")
			w.click("Create")
			w.wait("This changes nothing.")
		}},
		{"add, offline", "offline", dialog("Add…", "modrinth cannot be reached")},
		{"update", "pack", dialog("Update all…", "These move")},
		{"new versions", "pack", choose("More", "New versions…", "Check what this does")},
		{"new versions, checked", "pack", func(w *sweep) {
			w.choose("More", "New versions…")
			w.wait("Check what this does")
			w.click("Check what this does")
			w.wait("already")
		}},
		{"pack settings", "pack", choose("More", "Pack settings…", "Save")},
		{"entry settings", "pack", entry("Sodium", dialog("Edit…", "Settings of"))},
		{"remove", "pack", entry("Sodium", choose("More for this entry", "Remove…", "Remove Sodium?"))},
		{"player name", "pack", func(w *sweep) {
			w.app.Engine.SetConfig("player_name", app.ConfigEntry{Key: "player_name"})
			w.click("Play")
			w.wait("Save and play")
		}},
		{"world", "pack", func(w *sweep) {
			w.choose("More", "Play in a world…")
			w.wait("The name of its folder in saves")
		}},
	}
}

type plainError string

func (e plainError) Error() string { return string(e) }

func errFor(text string) error { return plainError(text) }

func newSweep(t *testing.T, sc scene, scale float32) *sweep {
	t.Helper()
	ui.TakeTurn(t)
	a, err := fixture.Open(t.TempDir(), sc.fixture)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	v := New(a.Library, a.Engine, a.Tasks)
	tt := ui.NewTesterWith(v.View, 1600, 900, ui.TesterOptions{Preferences: ui.Preferences{TextScale: scale}, ReduceMotion: true})
	t.Cleanup(tt.Close)
	w := &sweep{t: t, app: a, v: v, tt: tt}
	v.Nav.Set(a.Screen)
	a.Begin()
	switch sc.fixture {
	case "pack", "crashed-game", "running-game", "offline":
		w.wait("Sodium")
	case "busy":
		w.wait("Cancel") // of the change that waits for the one before it
	case "failed-task":
		w.wait("changed on disk")
	}
	if sc.open != nil {
		sc.open(w)
	}
	w.settle()
	return w
}

// settle draws frames until what the view reads has come in.
func (w *sweep) settle() {
	for range 3 {
		w.v.TaskRev.Update(func(v int) int { return v + 1 })
		w.tt.Frame()
		time.Sleep(time.Millisecond)
	}
}

func (w *sweep) wait(text string) {
	w.t.Helper()
	for deadline := time.Now().Add(3 * time.Second); !w.tt.HasText(text); w.settle() {
		if time.Now().After(deadline) {
			w.t.Fatalf("no %q; texts %q", text, w.tt.Texts())
		}
	}
}

func (w *sweep) click(label string) {
	w.t.Helper()
	w.settle()
	if err := w.tt.Click(label); err != nil {
		w.t.Fatalf("click %q: %v", label, err)
	}
	w.settle()
}

// choose opens the menu of a button, and chooses an item of it.
func (w *sweep) choose(menu, item string) {
	w.t.Helper()
	w.click(menu)
	if err := w.tt.ChooseMenuItem(item); err != nil {
		w.t.Fatalf("%v; menu %q", err, w.tt.Menu())
	}
	w.settle()
}

// controlRoles are what a user acts on, as opposed to what holds it. Rows and
// items of a list are left out: a list always cuts its last one.
var controlRoles = map[ui.AccessRole]string{
	ui.RoleButton: "button", ui.RoleLink: "link", ui.RoleCheckBox: "check box", ui.RoleTextField: "field",
	ui.RoleMenuButton: "menu", ui.RolePopUpButton: "select",
}

// scrollRoles are what scrolls. One that runs out of the window hides its end for
// good, for it believes that the end shows.
var scrollRoles = map[ui.AccessRole]string{ui.RoleScroll: "scroll view", ui.RoleTable: "table", ui.RoleList: "list"}

// layoutProblems are the controls that have no name, the ones that take input but
// cannot be seen whole, not even after scrolling, and what scrolls but is cut off.
func layoutProblems(tt *ui.Tester) []string {
	var out []string
	for _, a := range tt.AccessAll() {
		if kind, ok := scrollRoles[a.Role]; ok && !shown(a) && !scrollsIntoView(tt, a) {
			out = append(out, fmt.Sprintf("%s %q is cut off", kind, a.Name))
		}
		kind, ok := controlRoles[a.Role]
		if !ok {
			continue
		}
		if strings.TrimSpace(a.Name) == "" {
			out = append(out, fmt.Sprintf("%s without a name", kind))
			continue
		}
		if !a.Disabled && !shown(a) && !scrollsIntoView(tt, a) {
			out = append(out, fmt.Sprintf("%s %q cannot be reached", kind, a.Name))
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// shown reports whether all of the element shows, but for a rounding error.
func shown(a ui.AccessInfo) bool {
	const slack = 1.5
	return a.Bounds.W > a.UnclippedBounds.W-slack && a.Bounds.H > a.UnclippedBounds.H-slack
}

func byID(tt *ui.Tester) map[uint64]ui.AccessInfo {
	out := map[uint64]ui.AccessInfo{}
	for _, a := range tt.AccessAll() {
		out[a.ID] = a
	}
	return out
}

// scrollsIntoView turns the wheel over what holds the element, from the inside
// out, as a user does, and reports whether all of it shows then. It scrolls back.
func scrollsIntoView(tt *ui.Tester, a ui.AccessInfo) bool {
	for parent := a.ParentID; parent != 0; {
		all := byID(tt)
		holder, ok := all[parent]
		if !ok {
			return false
		}
		parent = holder.ParentID
		if holder.Bounds.W <= 0 || holder.Bounds.H <= 0 {
			continue
		}
		box, view := all[a.ID].UnclippedBounds, holder.Bounds
		dx, dy := past(box.X, box.W, view.X, view.W), past(box.Y, box.H, view.Y, view.H)
		if dx == 0 && dy == 0 {
			continue
		}
		at := middle(view)
		tt.Scroll(at, dx, dy)
		tt.Frame()
		defer func() {
			tt.Scroll(at, -dx, -dy)
			tt.Frame()
		}()
		if now, ok := byID(tt)[a.ID]; ok && shown(now) {
			return true
		}
	}
	return false
}

// past is how far to scroll for from..from+size to be within at..at+room.
func past(from, size, at, room float32) float32 {
	const margin = 4
	switch {
	case from < at:
		return from - at - margin
	case from+size > at+room:
		return from + size - at - room + margin
	default:
		return 0
	}
}

func TestLayoutSweep(t *testing.T) {
	found := map[string]bool{}
	for _, sc := range scenes() {
		for _, scale := range []float32{1, 1.5} {
			t.Run(fmt.Sprintf("%s/%.0f%%", sc.name, scale*100), func(t *testing.T) {
				w := newSweep(t, sc, scale)
				for _, size := range sweepSizes {
					for _, dark := range []bool{false, true} {
						w.tt.Resize(size[0], size[1])
						w.tt.SetDark(dark)
						w.settle()
						look := "light"
						if dark {
							look = "dark"
						}
						for _, problem := range layoutProblems(w.tt) {
							at := fmt.Sprintf("%s, %.0fx%.0f, %.0f%%: %s", sc.name, size[0], size[1], scale*100, problem)
							if found[at] {
								continue // in the light appearance already
							}
							found[at] = true
							if _, known := knownLayoutProblems[at]; !known {
								t.Errorf("%s (%s)", at, look)
							}
						}
					}
				}
			})
		}
	}
	if t.Failed() {
		return // a scene that did not open found nothing
	}
	for _, at := range slices.Sorted(maps.Keys(knownLayoutProblems)) {
		if !found[at] {
			t.Errorf("fixed, so take it off knownLayoutProblems: %s", at)
		}
	}
}

// The sweep is only worth something when it finds what is wrong.
func TestLayoutProblemsAreFound(t *testing.T) {
	tall := s.Height(400)
	for name, c := range map[string]struct {
		view func()
		want []string
	}{
		"fine": {func() { ui.Button("Save") }, nil},
		"no name": {func() {
			ui.TextInput(ui.NewSignal("")).Placeholder("")
		}, []string{"field without a name"}},
		"below the window": {func() {
			ui.Column().Children(func() { ui.Column().Style(tall, s.Shrink(0)); ui.Button("Save") })
		}, []string{`button "Save" cannot be reached`}},
		"below the window, disabled": {func() {
			ui.Column().Children(func() { ui.Column().Style(tall, s.Shrink(0)); ui.Button("Save").Disabled(true) })
		}, nil},
		"below, but it scrolls": {func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Column().Children(func() { ui.Column().Style(tall, s.Shrink(0)); ui.Button("Save") })
			})
		}, nil},
		"scrolls, but is cut off itself": {func() {
			ui.Column().Children(func() {
				ui.Column().Style(s.Height(100), s.Shrink(0))
				ui.ScrollView().Label("Notes").Style(s.Height(180), s.Shrink(0)).Children(func() { ui.Column().Style(tall) })
			})
		}, []string{`scroll view "Notes" is cut off`}},
		"cut on the right": {func() {
			ui.Row().Children(func() { ui.Column().Style(s.Width(280), s.Shrink(0)); ui.Button("Save") })
		}, []string{`button "Save" cannot be reached`}},
	} {
		t.Run(name, func(t *testing.T) {
			ui.TakeTurn(t)
			tt := ui.NewTester(c.view, 300, 200)
			defer tt.Close()
			tt.Frame()
			if got := layoutProblems(tt); !slices.Equal(got, c.want) {
				t.Errorf("found %q, want %q", got, c.want)
			}
		})
	}
}
