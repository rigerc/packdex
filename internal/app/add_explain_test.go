package app

import (
	"context"
	"slices"
	"testing"

	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

func TestAddExplainsDependencies(t *testing.T) {
	w := standard(t)
	releases := w.mr.releases[mrWay]
	releases[0].Dependencies = append(releases[0].Dependencies,
		platform.Dependency{Kind: platform.DependencyOptional, ProjectID: mrJEI, VersionID: ""},
		platform.Dependency{Kind: platform.DependencyOptional, ProjectID: "UNKNOWN1", VersionID: ""})
	res, _, err := w.d.Add(context.Background(), w.dir, AddOptions{Refs: []string{"waystones"}, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if want := []Suggestion{{For: "waystones", Slug: "jei", Name: "jei", Source: model.Modrinth}}; !slices.Equal(res.Optional, want) {
		t.Fatalf("optional = %+v", res.Optional)
	}
	i := slices.IndexFunc(res.Changes, func(c Change) bool { return c.Key == "balm" })
	if i < 0 || !slices.Equal(res.Changes[i].NeededBy, []string{"waystones"}) {
		t.Fatalf("changes = %+v", res.Changes)
	}
}
