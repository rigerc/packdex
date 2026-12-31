package catalog_test

import (
	"context"
	"testing"
	"time"

	"github.com/rigerc/packdex/internal/catalog"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

func TestSharedWait(t *testing.T) {
	t.Parallel()
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	wait := new(catalog.Wait)
	fake := &server{handler: limited("600")}
	primary := fake.start(t)
	search := func() *catalog.Auto {
		t.Helper()
		auto := catalog.NewAuto(primary, directCatalog(), catalog.AutoOptions{
			Timeout: time.Minute, Now: func() time.Time { return now }, Wait: wait,
		})
		if _, err := auto.Search(context.Background(), platform.Query{Text: "sodium", Type: model.TypeMod, Minecraft: "", Loader: "", Limit: 0}); err != nil {
			t.Fatal(err)
		}
		return auto
	}
	for _, step := range []struct {
		after    time.Duration
		requests int32
	}{{0, 1}, {0, 1}, {10*time.Minute - time.Second, 1}, {time.Second, 2}} {
		now = now.Add(step.after)
		auto := search()
		if got := fake.requests.Load(); got != step.requests {
			t.Fatalf("requests = %d, want %d", got, step.requests)
		}
		// Each Auto that does without ModDex says so.
		if warnings := auto.Warnings(); len(warnings) != 1 || warnings[0].Code != catalog.CodeCatalogUnavailable {
			t.Fatalf("warnings = %+v", warnings)
		}
	}
}
