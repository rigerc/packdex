package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"

	"github.com/rigerc/packdex/desktop/internal/fixture"
	"github.com/rigerc/packdex/desktop/internal/view"
)

// The view runs without a window in tests, at the size the window opens at
// and at the smallest size the plan allows.
func TestView(t *testing.T) {
	cases := []struct {
		name          string
		width, height float32
	}{
		{"default", defaultWidth, defaultHeight},
		{"smallest", minWidth, minHeight},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, err := fixture.New(t.TempDir(), fixture.Pack{Folder: "mypack", Overview: app.OverviewResult{
				Name: "My Pack", Minecraft: "1.21.1", Loader: model.Loader{Name: "neoforge", Version: "21.1.1"}, Mods: 2, HasLock: true,
			}})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(a.Close)
			v := view.New(a.Library, a.Engine, nil)
			v.PickFolder = func() (string, error) { return "", nil }

			tt := ui.NewTester(func() { v.View() }, tc.width, tc.height)
			t.Cleanup(tt.Close)

			for _, want := range []string{"All packs", "My Pack"} {
				if !tt.HasText(want) {
					t.Errorf("view does not show %q; texts %v", want, tt.Texts())
				}
			}
			if u := tt.Untracked(); len(u) > 0 {
				t.Errorf("signals read once, outside any binding, at %v", u)
			}
			if w := tt.OwnedWrites(); len(w) > 0 {
				t.Errorf("signals written where 1.0 forbids it, at %v", w)
			}
			if s := tt.StaticEffects(); len(s) > 0 {
				t.Errorf("effects that read no signal, at %v", s)
			}
		})
	}
}

func TestDesktopPollerStopsAndCannotRestart(t *testing.T) {
	a := &desktopApp{}
	a.startGameStatusPoller(&view.App{}, nil)
	a.stopGameStatusPoller()

	a.pollMu.Lock()
	if a.pollCancel != nil || a.pollDone != nil || !a.pollStopped {
		t.Errorf("poller state after stop: cancel=%t done=%t stopped=%t", a.pollCancel != nil, a.pollDone != nil, a.pollStopped)
	}
	a.pollMu.Unlock()

	a.startGameStatusPoller(&view.App{}, nil)
	a.pollMu.Lock()
	defer a.pollMu.Unlock()
	if a.pollCancel != nil || a.pollDone != nil {
		t.Error("poller restarted after shutdown")
	}
}
