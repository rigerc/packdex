package app

import (
	"context"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func TestPinFailuresWriteNothing(t *testing.T) {
	w := standard(t)
	w.add("waystones")
	before := w.both()
	for name, c := range map[string]struct {
		key, version string
		remove       bool
		code         model.Code
	}{
		"unknown key":     {"nope", "", false, model.CodeNotFound},
		"unknown version": {"waystones", "9", false, model.CodeNoVersion},
		"both":            {"waystones", "1.0", true, model.CodeUsage},
		"dependency":      {"balm", "", true, model.CodeUsage},
	} {
		_, _, err := w.d.Pin(context.Background(), w.dir, c.key, c.version, c.remove)
		if model.CodeOf(err) != c.code || w.both() != before {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Pinning a dependency puts it in the manifest.
	res, warnings, err := w.d.Pin(context.Background(), w.dir, "balm", "", false)
	if err != nil || res.Pin != "1.0" || len(warnings) == 0 || w.pack().Lock.Entries["balm"].Request == nil {
		t.Fatalf("pin dependency = %+v, %v, %v", res, warnings, err)
	}
}
