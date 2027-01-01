package view

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"

	"github.com/rigerc/packdex/desktop/internal/engine"
	"github.com/rigerc/packdex/desktop/internal/fixture"
	"github.com/rigerc/packdex/desktop/internal/tasks"
)

// screen is the whole view over fakes, with packs named "Pack 0" and so on.
type screen struct {
	*testing.T
	app    *App
	engine *engine.Fake
	tasks  *tasks.Manager
	dirs   []string
	posts  chan func() // what the model wants done on the thread of the view
	tt     *ui.Tester
}

func newScreen(t *testing.T, packs int, width, height float32) *screen {
	t.Helper()
	list := make([]fixture.Pack, packs)
	for i := range list {
		list[i] = fixture.Pack{Folder: fmt.Sprintf("p%d", i), Overview: app.OverviewResult{
			Name: fmt.Sprintf("Pack %d", i), Minecraft: "1.21.1",
			Loader: model.Loader{Name: "neoforge", Version: "21.1.219"}, HasLock: true,
		}}
	}
	a := libraryOf(t, list...)
	posts := make(chan func(), 64)
	a.Library.SetPost(func(fn func()) { posts <- fn })
	v := New(a.Library, a.Engine, a.Tasks)
	tt := ui.NewTester(v.View, width, height)
	t.Cleanup(tt.Close)
	tt.Frame()
	return &screen{T: t, app: v, engine: a.Engine, tasks: a.Tasks, dirs: a.Dirs, posts: posts, tt: tt}
}

func (s *screen) click(label string) {
	s.Helper()
	if err := s.tt.Click(label); err != nil {
		s.Fatalf("click %q: %v; texts %q", label, err, s.tt.Texts())
	}
	s.tt.Frame()
}

// open shows the screen of a pack, or "all" or "activity".
func (s *screen) open(nav string) {
	s.Helper()
	s.app.Nav.Set(nav)
	s.tt.Frame()
	s.tt.Frame()
}

// progress is what the window does after a task reports something.
func (s *screen) progress() {
	for len(s.posts) > 0 {
		(<-s.posts)()
	}
	s.app.TaskRev.Update(func(v int) int { return v + 1 })
	s.tt.Frame()
}

// eventually draws frames until done holds.
func (s *screen) eventually(what string, done func() bool) {
	s.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		s.progress()
		if done() {
			return
		}
	}
	s.Fatalf("%s did not happen; texts %q", what, s.tt.Texts())
}

func middle(r ui.Rect) ui.Point { return ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2} }

// rowOf is a point in the table's row of the first pack, at the column.
func (s *screen) rowOf(column string) ui.Point {
	s.Helper()
	if !s.app.Library.Table.Peek() {
		s.click("Table")
	}
	head, ok := s.tt.Find(column)
	cell, ok2 := s.tt.Find("Ready")
	if !ok || !ok2 {
		s.Fatalf("no column %q; texts %q", column, s.tt.Texts())
	}
	return ui.Point{X: head.X + head.W/2, Y: middle(cell).Y}
}

func TestPlayButtonOfARowCanBeReached(t *testing.T) {
	for _, size := range [][2]float32{{860, 560}, {1100, 720}, {1239, 720}, {1240, 720}, {1600, 900}} {
		t.Run(fmt.Sprint(size[0]), func(t *testing.T) {
			s := newScreen(t, 2, size[0], size[1])
			at := s.rowOf("Play")
			if at.X > size[0] {
				t.Fatalf("the Play column is at %+v in a window %v wide", at, size[0])
			}
			s.tt.ClickAt(at)
			s.eventually("play", func() bool { return len(s.tasks.Snapshots()) == 1 })
			if got := s.tasks.Snapshots()[0].PackDir; got != s.dirs[0] {
				t.Errorf("played %q", got)
			}
		})
	}
}

func TestSelectingAPackDoesNotOpenIt(t *testing.T) {
	s := newScreen(t, 3, 1100, 720)
	at := s.rowOf("Name")
	s.tt.ClickAt(at)
	s.tt.Frame()
	if got := s.app.Nav.Peek(); got != "all" {
		t.Fatalf("a click opened %q", got)
	}
	s.tt.Key(0, ui.KeyDown)
	s.tt.Frame()
	if got := s.app.Nav.Peek(); got != "all" {
		t.Fatalf("the Down key opened %q", got)
	}
	s.tt.Key(0, ui.KeyEnter)
	s.tt.Frame()
	if got := s.app.Nav.Peek(); got != s.dirs[1] {
		t.Errorf("Enter opened %q, want %q", got, s.dirs[1])
	}
}

func TestProblemShowsOnEveryScreen(t *testing.T) {
	s := newScreen(t, 1, 1100, 720)
	s.engine.ConfigGetFn = func(string) (app.ConfigEntry, error) {
		return app.ConfigEntry{}, &model.Error{Code: model.CodeUsage, Message: "config is broken", Hint: "fix it like this"}
	}
	s.open(s.dirs[0])
	waitForText(t, s.tt, "About this pack")
	s.click("Play")
	for _, nav := range []string{s.dirs[0], "activity", "all"} {
		s.open(nav)
		if !s.tt.HasText("config is broken") || !s.tt.HasText("fix it like this") {
			t.Errorf("%s does not show the problem: %q", nav, s.tt.Texts())
		}
	}
	// Reading the packs again is no reason to hide it.
	s.app.Library.RefreshAllSync()
	s.progress()
	if !s.tt.HasText("config is broken") {
		t.Error("a refresh hid the problem")
	}
	s.click("Dismiss")
	if s.tt.HasText("config is broken") {
		t.Error("the problem stayed")
	}
}

func TestFailedTaskShowsWhatToDo(t *testing.T) {
	s := newScreen(t, 1, 1100, 720)
	s.tasks.Submit(tasks.KindPlay, s.dirs[0], "Pack 0", func(context.Context, *tasks.Task) (tasks.Result, error) {
		return tasks.Result{}, &model.Error{Code: model.CodeConflict, Message: "mods are missing", Hint: "add them", Entries: []string{"jei"}}
	})
	s.open("activity")
	s.eventually("the error", func() bool {
		return s.tt.HasText("mods are missing") && s.tt.HasText("add them") && s.tt.HasText("jei")
	})
}

func TestStopCancelsAPackThatPrepares(t *testing.T) {
	s := newScreen(t, 1, 1100, 720)
	started := make(chan struct{})
	s.engine.PlayFn = func(ctx context.Context, _ app.PlayRequest) (app.PlayResult, []model.Warning, error) {
		close(started)
		<-ctx.Done()
		return app.PlayResult{}, nil, ctx.Err()
	}
	s.open(s.dirs[0])
	waitForText(t, s.tt, "About this pack")
	s.click("Play")
	<-started
	s.click("Cancel")
	s.eventually("the end of both", func() bool { return !s.tasks.HasRunning() })
	got := s.tasks.Snapshots()
	if len(got) != 2 || got[0].Kind != tasks.KindStop || got[0].Status != tasks.StatusSucceeded || got[1].Status != tasks.StatusCancelled {
		t.Errorf("tasks %+v", got)
	}
}

// Progress comes ten times a second, and must not take the button away from
// under the pointer.
func TestCancelWorksDuringProgress(t *testing.T) {
	for name, nav := range map[string]func(s *screen) string{
		"activity": func(*screen) string { return "activity" },
		"game":     func(s *screen) string { return s.dirs[0] },
	} {
		t.Run(name, func(t *testing.T) {
			s := newScreen(t, 1, 1100, 720)
			report := make(chan app.Event)
			s.engine.PlayFn = func(ctx context.Context, q app.PlayRequest) (app.PlayResult, []model.Warning, error) {
				for {
					select {
					case e := <-report:
						q.Progress(e)
						report <- e
					case <-ctx.Done():
						return app.PlayResult{}, nil, ctx.Err()
					}
				}
			}
			event := func(e app.Event) {
				report <- e
				<-report
				s.progress()
			}
			s.open(s.dirs[0])
			waitForText(t, s.tt, "About this pack")
			s.click("Play")
			s.open(nav(s))
			event(app.Event{Message: "getting files"})
			event(app.Event{Done: 41, Total: 96, Bytes: 12_000_000, TotalBytes: 50_000_000})
			if !s.tt.HasText("41 of 96 files · 12.0 of 50.0 MB") {
				t.Errorf("no progress: %q", s.tt.Texts())
			}
			at, ok := s.tt.Find("Cancel")
			if !ok {
				t.Fatalf("no Cancel: %q", s.tt.Texts())
			}
			s.tt.Press(middle(at), 0)
			event(app.Event{Done: 42, Total: 96, Bytes: 13_000_000, TotalBytes: 50_000_000})
			s.tt.Release(middle(at))
			s.eventually("the cancel", func() bool {
				return slices.ContainsFunc(s.tasks.Snapshots(), func(v tasks.View) bool {
					return v.Kind == tasks.KindPlay && v.Status == tasks.StatusCancelled
				})
			})
		})
	}
}

func TestGameLogKeepsItsPlace(t *testing.T) {
	s := newScreen(t, 1, 1100, 720)
	log := filepath.Join(s.dirs[0], "game.log")
	var text strings.Builder
	for i := range 300 {
		fmt.Fprintf(&text, "\x1b[32mline %03d\x1b[0m\n", i)
	}
	if err := os.WriteFile(log, []byte(text.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	s.engine.GameStatusFn = func(dir string) (app.GameStatusResult, error) {
		code := 1
		return app.GameStatusResult{Dir: dir, Log: log, Last: &app.GameEnd{ExitCode: &code, Failed: true}}, nil
	}
	s.open(s.dirs[0])
	waitForText(t, s.tt, "About this pack")
	s.click("Game")
	find := func() ui.Rect {
		for _, x := range s.tt.Texts() {
			if strings.HasPrefix(x, "line 000\nline 001") {
				r, _ := s.tt.Find(x)
				return r
			}
		}
		return ui.Rect{}
	}
	s.eventually("the log, without colour codes", func() bool { return find().H > 0 })
	if !s.tt.HasText("The last game failed with exit code 1") {
		t.Errorf("the failure is not shown: %q", s.tt.Texts())
	}
	title, _ := s.tt.Find("Log")
	if r := find(); r.Y+r.H > title.Y+540 {
		t.Errorf("the log does not show its end: %+v below %+v", r, title)
	}
	s.tt.Scroll(ui.Point{X: title.X + 40, Y: title.Y + 100}, 0, -500)
	s.tt.Frame()
	scrolled := find()
	calls := len(s.engine.StatusCalls)
	s.app.GameRefresh.Update(func(v int) int { return v + 1 })
	for i := 0; i < 50; i++ {
		s.tt.Frame()
		time.Sleep(2 * time.Millisecond)
	}
	if len(s.engine.StatusCalls) == calls {
		t.Fatal("no refresh")
	}
	if got := find(); got.Y != scrolled.Y {
		t.Errorf("a refresh moved the log from %v to %v", scrolled.Y, got.Y)
	}
}

func TestFolderCanBeRemoved(t *testing.T) {
	s := newScreen(t, 2, 1100, 720)
	s.click("Folders…")
	s.eventually("folders dialog", func() bool { return s.tt.HasText("Library folders") })
	if !s.tt.HasText(s.dirs[0]) {
		t.Fatalf("missing root path; texts %q", s.tt.Texts())
	}
	if err := s.tt.Click("Remove from list: " + s.dirs[0]); err != nil {
		t.Fatalf("click remove: %v; texts %q", err, s.tt.Texts())
	}
	s.tt.Frame()
	s.eventually("the removal", func() bool { return !s.tt.HasText("Pack 0") && s.tt.HasText("Pack 1") })
	if _, err := os.Stat(filepath.Join(s.dirs[0], "packdex.toml")); err != nil {
		t.Error("the pack itself is gone", err)
	}
}

func TestFoldersDialogShowsMissingRootAndCount(t *testing.T) {
	s := newScreen(t, 2, 1100, 720)
	missing := filepath.Join(t.TempDir(), "missing")
	if err := s.app.Library.AddRoot(missing); err != nil {
		t.Fatal(err)
	}
	s.eventually("missing root added", func() bool {
		for _, r := range s.app.Library.Roots.Get() {
			if r == missing {
				return true
			}
		}
		return false
	})
	s.click("Folders…")
	s.eventually("folders dialog", func() bool { return s.tt.HasText("Library folders") })
	if !s.tt.HasText(missing) {
		t.Fatalf("missing root path not shown; texts %q", s.tt.Texts())
	}
	if !s.tt.HasText("Missing") {
		t.Fatalf("missing status not shown; texts %q", s.tt.Texts())
	}
	if !s.tt.HasText("1 pack") {
		t.Fatalf("pack count not shown; texts %q", s.tt.Texts())
	}
	if err := s.tt.Click("Remove from list: " + missing); err != nil {
		t.Fatalf("click remove missing: %v; texts %q", err, s.tt.Texts())
	}
	s.tt.Frame()
	s.eventually("missing root removed", func() bool {
		for _, r := range s.app.Library.Roots.Get() {
			if r == missing {
				return false
			}
		}
		return !s.tt.HasText(missing)
	})
}

func TestLastGame(t *testing.T) {
	zero, four := 0, 4
	for want, last := range map[string]*app.GameEnd{
		"":                               nil,
		"The last game was stopped":      {Stopped: true, ExitCode: &four},
		"with exit code 4":               {Failed: true, ExitCode: &four},
		"The last game crashed":          {Failed: true, ExitCode: &zero},
		"The last game ended normally":   {ExitCode: &zero},
		"ended while packdex was closed": {},
	} {
		if got, failed := lastGame(last); !strings.Contains(got, want) || failed != (last != nil && last.Failed) {
			t.Errorf("%+v: %q %v", last, got, failed)
		}
	}
}
