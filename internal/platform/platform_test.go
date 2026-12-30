package platform

import (
	"context"
	"reflect"
	"testing"
)

type warmer struct {
	Platform
	got []Needs
}

func (w *warmer) Warm(_ context.Context, n Needs) { w.got = append(w.got, n) }

func TestWarm(t *testing.T) {
	t.Parallel()
	needs := Needs{Projects: []string{"a"}, Releases: nil, Hashes: nil}
	// A platform that cannot, or none at all, is not an error.
	Warm(context.Background(), nil, needs)
	Warm(context.Background(), struct{ Platform }{nil}, needs)
	w := &warmer{Platform: nil, got: nil}
	Warm(context.Background(), w, needs)
	if !reflect.DeepEqual(w.got, []Needs{needs}) {
		t.Errorf("got %+v", w.got)
	}
}
