package view

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"

	"github.com/rigerc/packdex/desktop/internal/tasks"
)

// skipEULA has play not ask about the EULA, in a dialog that tests do not have.
func (w *sweep) skipEULA() {
	play := w.app.Engine.PlayFn
	w.app.Engine.PlayFn = func(ctx context.Context, q app.PlayRequest) (app.PlayResult, []model.Warning, error) {
		q.Confirm = nil
		return play(ctx, q)
	}
}

func TestPlayShowsTheGameAndStopEndsIt(t *testing.T) {
	w := newSweep(t, scene{name: "", fixture: "pack", open: nil}, 1)
	dir := w.v.Nav.Peek()
	w.skipEULA()
	w.click("Play")
	w.wait("The game is running")
	if got := w.v.Nav.Peek(); got != dir {
		t.Fatalf("play went to %q", got)
	}
	w.wait("Stop game")
	if _, ok := w.tt.AccessByRole(ui.RoleButton, "Play"); ok {
		t.Error("a game that runs can be played")
	}
	// The library and the sidebar say so too.
	w.v.Nav.Set("all")
	w.settle()
	w.wait("Running")
	if _, ok := w.tt.AccessByRole(ui.RoleButton, "Stop"); !ok {
		t.Errorf("no Stop on the card: %q", w.tt.Texts())
	}
	// The pack comes back at its game.
	w.v.Nav.Set(dir)
	w.settle()
	w.wait("The game is running")
	w.click("Stop game")
	w.wait("Not running")
	if calls := w.app.Engine.CallsOf("StopGame"); len(calls) > 1 {
		t.Errorf("stopped %d times", len(calls))
	}
}

func TestAnotherPackShowsItsContent(t *testing.T) {
	w := newSweep(t, scene{name: "", fixture: "library", open: nil}, 1)
	w.skipEULA()
	w.click("Play")
	w.wait("The game is running")
	w.v.Nav.Set(w.app.Dirs[1])
	w.settle()
	w.wait("About this pack")
}

func TestReasonOfACrashComesBeforeTheLog(t *testing.T) {
	w := newSweep(t, scene{name: "", fixture: "crashed-game", open: nil}, 1)
	w.click("Game")
	w.wait("Create needs Flywheel 1.0 or later")
	reason, _ := w.tt.Find("Create needs Flywheel 1.0 or later")
	log, ok := w.tt.Find("Log")
	if !ok || reason.Y > log.Y {
		t.Errorf("the reason is at %v, the log at %v", reason, log)
	}
}

func TestTaskState(t *testing.T) {
	seen := map[string]bool{}
	for _, status := range []tasks.Status{
		tasks.StatusWaiting, tasks.StatusRunning, tasks.StatusSucceeded, tasks.StatusFailed, tasks.StatusCancelled,
	} {
		_, text := taskState(status)
		if text == "" || text == string(status) || seen[text] {
			t.Errorf("%s reads %q", status, text)
		}
		seen[text] = true
	}
}

func TestPackSettingsNameTheirFields(t *testing.T) {
	f := newAuthoringFixture(t)
	f.choose("More", "Pack settings…")
	for _, name := range []string{"Name", "Version", "Summary"} {
		if !f.tt.HasText(name) {
			t.Errorf("no visible name for %s", name)
		}
	}
	f.press(ui.RoleTextField, "Name")
	f.tt.Key(0, ui.KeyEnd)
	f.tt.Type(" 2")
	f.tt.Key(0, ui.KeyEnter)
	if got := f.finished(); !strings.Contains(strings.Join(f.eng.CallsOf("EditPack"), ""), "My Pack 2") {
		t.Errorf("Enter did not save: %+v, %q", got, f.eng.CallsOf("EditPack"))
	}
}

func TestGameOfNoPackIsEmpty(t *testing.T) {
	a := libraryOf(t, myPack())
	a.Engine.GameStatusFn = func(string) (app.GameStatusResult, error) {
		t.Error("asked about a game")
		return app.GameStatusResult{}, nil
	}
	if got := New(a.Library, a.Engine, a.Tasks).readGame(""); got.Dir != "" || got.Err != nil {
		t.Errorf("%+v", got)
	}
}

func TestCrashIsPointedOutUntilItIsSeen(t *testing.T) {
	w := newSweep(t, scene{name: "", fixture: "crashed-game", open: nil}, 1)
	const strip = "The last game crashed: Create needs Flywheel 1.0 or later"
	dir := w.v.Nav.Peek()
	w.wait(strip)
	w.click("See why")
	w.wait("The last game did not end well")
	w.click("Content")
	w.wait("10 entries")
	if w.tt.HasText(strip) {
		t.Error("the strip stays after the crash was looked at")
	}
	w.v.Nav.Set("all")
	w.settle()
	w.wait("Crashed")

	// The next game settles it.
	w.skipEULA()
	w.v.Nav.Set(dir)
	w.settle()
	w.click("Play")
	w.wait("The game is running")
	w.v.Nav.Set("all")
	w.settle()
	w.wait("Running")
	if w.tt.HasText("Crashed") {
		t.Errorf("still crashed: %q", w.tt.Texts())
	}
}

func TestCrashCanBeDismissed(t *testing.T) {
	w := newSweep(t, scene{name: "", fixture: "crashed-game", open: nil}, 1)
	w.wait("See why")
	w.click("Dismiss")
	if w.tt.HasText("See why") {
		t.Error("the strip stays after Dismiss")
	}
}

func TestCrashOf(t *testing.T) {
	failed := &app.GameEnd{Failed: true}
	for name, c := range map[string]struct {
		st     app.GameStatusResult
		want   bool
		reason string
	}{
		"never played":       {app.GameStatusResult{}, false, ""},
		"ended well":         {app.GameStatusResult{Last: &app.GameEnd{}}, false, ""},
		"failed":             {app.GameStatusResult{Last: failed, Reasons: []string{"a", "b"}}, true, "a"},
		"a report":           {app.GameStatusResult{CrashReport: "x"}, true, ""},
		"runs after a crash": {app.GameStatusResult{Running: true, Last: failed}, false, ""},
	} {
		if mark, got := crashOf(c.st); got != c.want || mark.Reason != c.reason {
			t.Errorf("%s: %+v %v", name, mark, got)
		}
	}
}
