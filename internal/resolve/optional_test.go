package resolve

import (
	"slices"
	"testing"

	"github.com/rigerc/packdex/internal/platform"
)

func TestOptionalDependencies(t *testing.T) {
	w := newWorld(t)
	may := func(project string) platform.Dependency {
		return platform.Dependency{Kind: platform.DependencyOptional, ProjectID: project, VersionID: ""}
	}
	w.release(mr, "a", "1", 1, may("mr-have"), may("mr-lack"), may("mr-lack"))
	w.release(mr, "have", "1", 1)
	m := testManifest(plain("a", "have"))
	res := resolveOK(t, w.resolver(), m, nil)
	if want := []Optional{{Parent: "a", Source: mr, ProjectID: "mr-lack"}}; !slices.Equal(res.Optional, want) {
		t.Fatalf("optional = %+v", res.Optional)
	}
	wantKeys(t, res.Lock, "a", "have")
	if again := resolveOK(t, w.resolver(), m, res.Lock, "a"); len(again.Optional) != 0 {
		t.Fatalf("an unchanged file suggests again: %+v", again.Optional)
	}
}
