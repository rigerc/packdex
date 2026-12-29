package app

import (
	"context"
	"slices"
	"testing"

	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

func TestAudit(t *testing.T) {
	w := standard(t)
	p := w.mr.projects[mrWay]
	p.License = ""
	w.mr.projects[mrWay] = p
	w.add("jei", "waystones")
	// The locked waystones release turns out to declare jei incompatible.
	w.mr.releases[mrWay][0].Dependencies = append(w.mr.releases[mrWay][0].Dependencies,
		platform.Dependency{Kind: platform.DependencyIncompatible, ProjectID: mrJEI, VersionID: ""})

	kinds := func(res AuditResult, key string) []string {
		var out []string
		for _, f := range res.Findings {
			if f.Key == key {
				out = append(out, f.Kind)
			}
		}
		return out
	}
	res, _, err := w.d.Audit(context.Background(), w.dir, false)
	if err != nil || !slices.Contains(kinds(res, "jei"), FindDisclosure) || !slices.Contains(kinds(res, "waystones"), FindMissingLicense) ||
		!slices.Contains(kinds(res, "waystones"), FindIncompatible) || len(res.Unchecked) != 0 {
		t.Fatalf("audit = %+v, %v", res, err)
	}
	_, _, err = w.d.Audit(context.Background(), w.dir, true)
	wantCode(t, err, model.CodeStrict)

	w.md.down = true
	res, _, err = w.d.Audit(context.Background(), w.dir, false)
	if err != nil || len(res.Unchecked) != 3 || !w.d.Catalog.Degraded() {
		t.Fatalf("audit without ModDex = %+v, %v", res, err)
	}
}
