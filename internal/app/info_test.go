package app

import (
	"context"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func TestInfo(t *testing.T) {
	w := standard(t)
	w.add("jei")
	for _, ref := range []string{"jei", "mr:jei"} {
		res, err := w.d.Info(context.Background(), w.dir, ref)
		if err != nil || res.Rating == nil || res.Rating.Attribution != ReviewsAttribution || res.InPack == nil || res.Delisted == nil {
			t.Fatalf("info %s = %+v, %v", ref, res, err)
		}
	}
	w.md.down = true
	res, err := w.d.Info(context.Background(), t.TempDir(), "jei")
	if err != nil || res.Rating != nil || res.Delisted != nil || res.ModDexAvailable || res.InPack != nil {
		t.Fatalf("info without ModDex = %+v, %v", res, err)
	}
	_, err = w.d.Info(context.Background(), w.dir, "https://example.com/a.jar")
	wantCode(t, err, model.CodeUsage)
}
