package fetch

import (
	"context"
	"slices"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

type preparing struct {
	*fake
	files [][]string // the file IDs of each call
	calls int        // downloads before the last Prepare
}

func (p *preparing) Prepare(_ context.Context, files []model.FileRef) {
	var ids []string
	for _, f := range files {
		ids = append(ids, f.FileID)
	}
	p.files, p.calls = append(p.files, ids), int(p.fake.calls.Load())
}

func TestFetchAllPrepares(t *testing.T) {
	o, plain := &preparing{fake: serving(content), files: nil, calls: 0}, serving(content)
	opts := options(t, plain)
	opts.Openers[model.CurseForge] = o
	f := New(opts)
	file := func(source model.Source, id string) model.FileRef {
		r := ref(source)
		r.FileID = id
		return r
	}
	ctx := context.Background()
	// Only what is not cached is asked for.
	if _, err := f.Fetch(ctx, file(model.CurseForge, "1")); err != nil {
		t.Fatal(err)
	}
	files := map[string]model.FileRef{
		"a": file(model.CurseForge, "1"), "b": file(model.CurseForge, "2"), "c": file(model.CurseForge, "3"), "d": file(model.Modrinth, "x"),
	}
	for range 2 { // the second time everything is cached
		if _, err := f.FetchAll(ctx, files); err != nil {
			t.Fatal(err)
		}
	}
	if len(o.files) != 1 || !slices.Equal(o.files[0], []string{"2", "3"}) || o.calls != 1 {
		t.Errorf("prepared %v after %d downloads", o.files, o.calls)
	}
}
