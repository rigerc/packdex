package app

import (
	"context"
	"reflect"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func TestWhy(t *testing.T) {
	w := standard(t)
	w.add("waystones", "cfonly")
	res, _, err := w.d.Why(context.Background(), w.dir, "balm")
	if err != nil || res.Requested || !reflect.DeepEqual(res.Paths, [][]string{{"cfonly", "balm"}, {"waystones", "balm"}}) {
		t.Fatalf("why = %+v, %v", res, err)
	}
	res, _, err = w.d.Why(context.Background(), w.dir, "waystones")
	if err != nil || !res.Requested || len(res.Paths) != 0 {
		t.Fatalf("why = %+v, %v", res, err)
	}
	_, _, err = w.d.Why(context.Background(), w.dir, "nope")
	wantCode(t, err, model.CodeNotFound)
}
