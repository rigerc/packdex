package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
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
			a := &app{}
			tt := ui.NewTester(a.view, tc.width, tc.height)
			t.Cleanup(tt.Close)

			for _, want := range []string{appName, "The pack library comes next."} {
				if !tt.HasExactText(want) {
					t.Errorf("view does not show %q; texts %q", want, tt.Texts())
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
			if tt.FrameRequested() {
				t.Error("view keeps asking for frames")
			}
		})
	}
}
