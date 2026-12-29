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
