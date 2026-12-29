package app

import (
	"context"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func TestSearch(t *testing.T) {
	w := standard(t)
	res, err := w.d.Search(context.Background(), w.dir, SearchOptions{Query: "jei", Type: "", Limit: 5})
	if err != nil || res.Minecraft != "1.21.1" || res.Loader != "neoforge" || res.Hits[0].Rating.Attribution != ReviewsAttribution {
		t.Fatalf("search = %+v, %v", res, err)
	}
	res, err = w.d.Search(context.Background(), t.TempDir(), SearchOptions{Query: "shade", Type: model.TypeShader, Limit: 5})
	if err != nil || res.Minecraft != "" || len(res.Hits) != 1 || res.Hits[0].Rating != nil {
		t.Fatalf("search outside a pack = %+v, %v", res, err)
	}
}
