package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"

	"github.com/rigerc/packdex/desktop/internal/engine"
	"github.com/rigerc/packdex/desktop/internal/library"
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
			root := t.TempDir()
			packDir := filepath.Join(root, "mypack")
			if err := os.MkdirAll(packDir, 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(packDir, "packdex.toml"), []byte("format = 1\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			store := filepath.Join(root, "library.json")
			if err := library.Save(store, library.File{Version: 1, Roots: []string{packDir}}); err != nil {
				t.Fatal(err)
			}

			eng := engine.NewFake()
			eng.SetOverview(packDir, app.OverviewResult{
				Dir: packDir, Name: "My Pack", Minecraft: "1.21.1",
				Loader: model.Loader{Name: "neoforge", Version: "21.1.1"},
				Mods:   2, HasLock: true,
			})

			m := library.NewModel(eng, store)
			m.SetWatchDisabled(true)
			m.RefreshAllSync()
			v := view.New(m, eng, nil)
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
