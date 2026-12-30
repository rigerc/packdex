package app

import (
	"context"
	"slices"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func TestRemoveKeepsWhatIsNeeded(t *testing.T) {
	w := standard(t)
	w.add("waystones", "balm")
	before := w.both()
	for _, keys := range [][]string{{"waystones", "nope"}, {"nope"}} {
		_, _, err := w.d.Remove(context.Background(), w.dir, keys)
		wantCode(t, err, model.CodeNotFound)
		if w.both() != before {
			t.Fatal("a failed rm wrote")
		}
	}
	res, _, err := w.d.Remove(context.Background(), w.dir, []string{"balm"})
	if err != nil || len(res.Kept) != 1 || !slices.Equal(res.Kept[0].NeededBy, []string{"waystones"}) || len(res.Removed) != 0 {
		t.Fatalf("rm = %+v, %v", res, err)
	}
	_, _, err = w.d.Remove(context.Background(), w.dir, []string{"balm"})
	wantCode(t, err, model.CodeConflict)
}

// Entries that wait for a CurseForge key, as an import without one leaves them,
// must not get in the way of rm.
func TestRemoveWithoutKey(t *testing.T) {
	ctx := context.Background()
	w := standard(t)
	w.write("addon.jar", needyJar(t, "addon", "cfonly", "[1,)"))
	w.add("addon.jar", "jei")
	delete(w.d.Platforms, model.CurseForge)
	for _, key := range []string{"cfonly", "other"} {
		w.write("packdex.toml", []byte(w.read("packdex.toml")+key+" = { source = \"curseforge\", curseforge = "+cfOnly+", pin = \"1\" }\n"))
	}

	// The missing mod may be in an entry that is not locked.
	res, _, err := w.d.Audit(ctx, w.dir, false)
	if err != nil || !slices.Equal(res.Unlocked, []string{"cfonly", "other"}) || slices.ContainsFunc(res.Findings, func(f Finding) bool { return f.Kind == FindModMissing }) {
		t.Fatalf("audit = %+v, %v", res, err)
	}
	for _, step := range []struct {
		key  string
		left []string
	}{{"jei", []string{"cfonly", "other"}}, {"other", []string{"cfonly"}}, {"cfonly", nil}} {
		_, warnings, err := w.d.Remove(ctx, w.dir, []string{step.key})
		if err != nil {
			t.Fatalf("rm %s: %v", step.key, err)
		}
		var left []string
		for _, x := range warnings {
			if x.Code == model.CodeKeyMissing {
				left = x.Entries
			}
		}
		if !slices.Equal(left, step.left) {
			t.Errorf("rm %s left %v, want %v", step.key, left, step.left)
		}
	}
	if got := w.pack().Lock.Entries; len(got) != 1 {
		t.Errorf("lock = %v", got)
	}
}
