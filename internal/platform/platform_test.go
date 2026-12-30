package platform

import (
	"context"
	"reflect"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

type warmer struct {
	Platform
	got []Needs
}

func (w *warmer) Warm(_ context.Context, n Needs) { w.got = append(w.got, n) }

func (w *warmer) Newest(projectID string, _ Filter, _ model.Channel) (Release, bool) {
	var r Release
	r.Version = "newest of " + projectID
	return r, true
}

func TestWarm(t *testing.T) {
	t.Parallel()
	needs := Needs{Projects: []string{"a"}, Releases: nil, Hashes: nil, Newest: nil}
	// A platform that cannot, or none at all, is not an error.
	Warm(context.Background(), nil, needs)
	Warm(context.Background(), struct{ Platform }{nil}, needs)
	w := &warmer{Platform: nil, got: nil}
	Warm(context.Background(), w, needs)
	if !reflect.DeepEqual(w.got, []Needs{needs}) {
		t.Errorf("got %+v", w.got)
	}
	if r, ok := Newest(w, "a", Filter{Minecraft: "", Loaders: nil}, ""); !ok || r.Version != "newest of a" {
		t.Errorf("got %+v %v", r, ok)
	}
	if _, ok := Newest(struct{ Platform }{nil}, "a", Filter{Minecraft: "", Loaders: nil}, ""); ok {
		t.Error("a platform that cannot tell did")
	}
}
