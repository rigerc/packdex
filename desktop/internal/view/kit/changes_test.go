package kit

import (
	"testing"

	"github.com/rigerc/packdex/internal/app"
)

func TestChangeLine(t *testing.T) {
	for name, c := range map[string]struct {
		change app.Change
		want   string
	}{
		"added":      {app.Change{Key: "jei", Name: "JEI", Action: app.ActionAdded, To: "19.0"}, "+ JEI 19.0"},
		"dependency": {app.Change{Key: "balm", Action: app.ActionAdded, To: "1.0", Dependency: true, NeededBy: []string{"waystones", "jei"}}, "+ balm 1.0 (dependency of waystones, jei)"},
		"removed":    {app.Change{Key: "jei", Action: app.ActionRemoved, From: "19.0"}, "− jei 19.0"},
		"updated":    {app.Change{Key: "jei", Name: "JEI", Action: app.ActionUpdated, From: "19.0", To: "19.1"}, "↑ JEI 19.0 → 19.1"},
		"paired":     {app.Change{Key: "jei", Action: app.ActionPaired}, "⇄ jei, paired with the other platform again"},
	} {
		if got := ChangeLine(c.change); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestSummary(t *testing.T) {
	if got := Summary(nil); got != "no changes to the lock" {
		t.Errorf("empty: %q", got)
	}
	got := Summary([]app.Change{{Action: app.ActionAdded}, {Action: app.ActionAdded}, {Action: app.ActionUpdated}, {Action: app.ActionRemoved}, {Action: app.ActionPaired}})
	if got != "2 added, 1 updated, 1 removed" {
		t.Errorf("summary: %q", got)
	}
}
