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

func TestSearchOffset(t *testing.T) {
	w := standard(t)
	w.md.down = true // the platforms answer, in no fixed order
	count := func(o SearchOptions) int {
		t.Helper()
		o.Query = "e"
		res, err := w.d.Search(context.Background(), w.dir, o)
		if err != nil {
			t.Fatal(err)
		}
		return len(res.Hits)
	}
	if all := count(SearchOptions{Limit: 10}); all != 3 {
		t.Fatalf("%d hits without an offset", all)
	}
	for _, c := range []struct {
		o    SearchOptions
		want int
	}{
		{SearchOptions{Limit: 2}, 2},
		{SearchOptions{Limit: 2, Offset: 2}, 1},
		{SearchOptions{Limit: 2, Offset: 1}, 2},
		{SearchOptions{Offset: 3}, 0},
		{SearchOptions{Limit: 5, Offset: 100}, 0},
	} {
		if got := count(c.o); got != c.want {
			t.Errorf("%+v: %d hits, want %d", c.o, got, c.want)
		}
	}
}

func TestSearchCarriesIconAndDownloads(t *testing.T) {
	w := standard(t)
	w.md.down = true
	p := w.of(model.Modrinth).projects[mrJEI]
	p.IconURL, p.Downloads = "https://cdn.modrinth.com/data/AAAAAAAA/icon.png", 1234
	w.of(model.Modrinth).projects[mrJEI] = p
	res, err := w.d.Search(context.Background(), w.dir, SearchOptions{Query: "jei", Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range res.Hits {
		if h.ModrinthID == mrJEI && h.IconURL == p.IconURL && h.Downloads == 1234 {
			return
		}
	}
	t.Errorf("hits = %+v", res.Hits)
}

func TestSearchSourceFilter(t *testing.T) {
	w := standard(t)
	w.md.down = true
	res, err := w.d.Search(context.Background(), w.dir, SearchOptions{Query: "e", Source: model.Modrinth, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Hits) == 0 {
		t.Fatal("expected modrinth hits")
	}
	for _, h := range res.Hits {
		if h.ModrinthID == "" {
			t.Fatalf("non-modrinth hit in modrinth-only search: %+v", h)
		}
	}
	res, err = w.d.Search(context.Background(), w.dir, SearchOptions{Query: "e", Source: model.CurseForge, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Hits) == 0 {
		t.Fatal("expected curseforge hits")
	}
	for _, h := range res.Hits {
		if h.CurseForgeID == "" {
			t.Fatalf("non-curseforge hit in curseforge-only search: %+v", h)
		}
	}
	res, err = w.d.Search(context.Background(), w.dir, SearchOptions{Query: "e", Source: model.GitHub, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Hits) != 0 {
		t.Fatalf("github search should be empty, got %+v", res.Hits)
	}
	_, err = w.d.Search(context.Background(), w.dir, SearchOptions{Query: "e", Source: model.URL})
	if err == nil || model.CodeOf(err) != model.CodeUsage {
		t.Fatalf("expected usage error, got %v", err)
	}
}
