package resolve

import (
	"slices"
	"testing"

	"github.com/rigerc/packdex/internal/manifest"
)

func TestLookupOnlyForUnmatched(t *testing.T) {
	w := newWorld(t)
	w.release(mr, "a", "1", 1, required("mr-lib"), required("mr-new"))
	w.release(mr, "lib", "1", 1)
	w.release(mr, "new", "1", 1)
	m := testManifest(plain("lib"))
	first := resolveOK(t, w.resolver(), m, nil)

	seen := func(ignore ...string) []string {
		// Pairing asks for the counterparts of new files as well, but only later.
		w.lookups = nil
		a := entry(manifest.Request{IgnoreDependencies: ignore})
		s := newSession(w.resolver(), testManifest(map[string]manifest.Entry{"lib": entry(manifest.Request{}), "a": a}), first.Lock)
		jobs, err := s.plan(nil)
		if err != nil {
			t.Fatal(err)
		}
		found, err := s.resolveAll(t.Context(), jobs)
		if err != nil {
			t.Fatal(err)
		}
		s.put("a", found[0])
		if _, err := s.gather(t.Context(), []string{"a"}); err != nil {
			t.Fatal(err)
		}
		slices.Sort(w.lookups)
		return w.lookups
	}
	if got := seen(); !slices.Equal(got, []string{"mr-new"}) {
		t.Fatalf("looked up %v", got)
	}
	// An ignored key may belong to the other platform.
	if got := seen("other"); !slices.Equal(got, []string{"mr-lib", "mr-new"}) {
		t.Fatalf("with ignores, looked up %v", got)
	}
}
