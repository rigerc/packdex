package app

import (
	"context"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func TestUpdateFailureWritesNothing(t *testing.T) {
	w := standard(t)
	w.add("jei", "waystones")
	before := w.both()
	_, _, err := w.d.Update(context.Background(), w.dir, []string{"nope"}, false, false)
	wantCode(t, err, model.CodeNotFound)
	w.mr.down = codedErr(model.CodeNetwork)
	_, _, err = w.d.Update(context.Background(), w.dir, nil, false, false)
	wantCode(t, err, model.CodeNetwork)
	if w.both() != before {
		t.Fatal("a failed update wrote")
	}
}

func TestUpdateOneDependency(t *testing.T) {
	w := standard(t)
	w.add("jei", "waystones")
	w.release(model.Modrinth, mrBalm, "2.0", makeJar(t, "balm", "2"))
	w.release(model.Modrinth, mrJEI, "2.0", makeJar(t, "jei", "2"))
	res, _, err := w.d.Update(context.Background(), w.dir, []string{"balm"}, false, false)
	if err != nil || len(res.Changes) != 1 || res.Changes[0].Key != "balm" || res.Changes[0].To != "2.0" {
		t.Fatalf("update = %+v, %v", res, err)
	}
	if w.pack().Lock.Entries["balm"].Request != nil {
		t.Fatal("updating must not request a dependency")
	}
}
