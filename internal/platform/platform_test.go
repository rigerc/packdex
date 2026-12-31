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

func TestNeedsOf(t *testing.T) {
	t.Parallel()
	needs := NeedsOf{}
	needs.On(model.CurseForge).Projects = append(needs.On(model.CurseForge).Projects, "1")
	needs.On(model.CurseForge).Releases = append(needs.On(model.CurseForge).Releases, "2")
	needs.On(model.GitHub).Releases = []string{"ignored"}
	mr, cf := &warmer{Platform: nil, got: nil}, &warmer{Platform: nil, got: nil}
	needs.Warm(context.Background(), map[model.Source]Platform{model.Modrinth: mr, model.CurseForge: cf})
	want := []Needs{{Projects: []string{"1"}, Releases: []string{"2"}, Hashes: nil, Newest: nil}}
	if len(mr.got) != 0 || !reflect.DeepEqual(cf.got, want) {
		t.Errorf("modrinth got %+v, curseforge %+v", mr.got, cf.got)
	}
	needs.Warm(context.Background(), nil) // no key: there is no such platform
}
