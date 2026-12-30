package resolve

import (
	"context"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func TestResolveRequirements(t *testing.T) {
	newer := map[string][]string{"neoforge": {"[21.1.65,)", "[21.1.0,21.1.1)"}}
	tests := []struct {
		name     string
		requires map[string]map[string][]string
		force    bool
		code     model.Code // "" means it resolves
	}{
		{name: "older than declared fails", requires: map[string]map[string][]string{"mr-a": newer}, code: model.CodeLoaderUnsatisfied},
		{name: "satisfied resolves", requires: map[string]map[string][]string{"mr-a": {"neoforge": {"[21,)"}}}},
		{name: "nothing declared resolves", requires: map[string]map[string][]string{"mr-a": {"friend": {"[1,)"}}}},
		{name: "minecraft is checked too", requires: map[string]map[string][]string{"mr-a": {"minecraft": {"[1.21,)"}}}},
		{name: "minecraft too new fails", requires: map[string]map[string][]string{"mr-a": {"minecraft": {"[1.22,)"}}}, code: model.CodeLoaderUnsatisfied},
		{name: "force turns it into a warning", requires: map[string]map[string][]string{"mr-a": newer}, force: true, code: model.CodeLoaderUnsatisfied},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld(t)
			w.requires = tt.requires
			w.release(mr, "a", "1", 1)
			w.link("a")
			r := w.resolver()
			r.Force = tt.force
			res, err := r.Resolve(context.Background(), testManifest(plain("a")), nil, []string{"a"})
			if tt.code != "" && !tt.force {
				if model.CodeOf(err) != tt.code || !strings.Contains(err.Error(), "a needs") {
					t.Fatalf("err = %v, want %s naming a", err, tt.code)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			e := res.Lock.Entries["a"]
			wantWarning := tt.force && tt.code != ""
			if wantWarning != (len(res.Warnings) > 0) {
				t.Fatalf("warnings = %+v", res.Warnings)
			}
			for _, warning := range res.Warnings {
				if warning.Code != model.CodeLoaderUnsatisfied || len(warning.Entries) != 1 || warning.Entries[0] != "a" {
					t.Fatalf("warning = %+v", warning)
				}
			}
			if tt.requires["mr-a"] == nil || len(lockRequirements(tt.requires["mr-a"])) == 0 {
				if len(e.Requirements) != 0 {
					t.Fatalf("requirements = %v", e.Requirements)
				}
				return
			}
			if len(e.Requirements) == 0 {
				t.Fatal("requirements were not stored")
			}
			// Only what the check can use is kept.
			for id := range e.Requirements {
				switch id {
				case "minecraft", "neoforge", "forge":
				default:
					t.Fatalf("stored the uncheckable id %q", id)
				}
			}
		})
	}
}

func TestResolveRequirementsOldEntry(t *testing.T) {
	// An entry that keeps its file still carries the ranges of the old lock,
	// and a loader version bump makes the resolver re-check them.
	w := newWorld(t)
	w.requires = map[string]map[string][]string{"mr-a": {"neoforge": {"[21.1.1,)"}}}
	w.release(mr, "a", "1", 1)
	w.link("a")
	m := testManifest(plain("a"))
	first, err := w.resolver().Resolve(context.Background(), m, nil, []string{"a"})
	if err != nil {
		t.Fatal(err)
	}
	e := first.Lock.Entries["a"]
	if len(e.Requirements) != 1 || len(e.Requirements["neoforge"]) != 1 {
		t.Fatalf("requirements = %+v", e.Requirements)
	}
	// The pack's new loader is older than what the stored range accepts.
	bumped := testManifest(plain("a"))
	bumped.Loader.Version = "21.1.0"
	w.requires = map[string]map[string][]string{"mr-a": {"neoforge": {"[99,)"}}}
	_, err = w.resolver().Resolve(context.Background(), bumped, first.Lock, []string{"a"})
	if model.CodeOf(err) != model.CodeLoaderUnsatisfied {
		t.Fatalf("err = %v", err)
	}
}

func TestRequirementsOnDependencies(t *testing.T) {
	// A dependency is checked like any other entry.
	w := newWorld(t)
	w.release(mr, "parent", "1", 1, required("b"))
	w.release(mr, "b", "1", 1)
	w.requires = map[string]map[string][]string{"mr-b": {"neoforge": {"[99,)"}}}
	_, err := w.resolver().Resolve(context.Background(), testManifest(plain("parent")), nil, []string{"parent"})
	if model.CodeOf(err) != model.CodeLoaderUnsatisfied {
		t.Fatalf("err = %v, want loader_unsatisfied", err)
	}
}

func TestLoaderUnsatisfiedCode(t *testing.T) {
	// The new code belongs to the exit 4 group (SPEC section 8).
	if got := model.CodeOf(&model.Error{Code: model.CodeLoaderUnsatisfied, Message: "m", Hint: "", Entries: nil, Err: nil}); got != model.CodeLoaderUnsatisfied {
		t.Fatalf("code = %s", got)
	}
}

func TestUnreadableRequirementWarns(t *testing.T) {
	w := newWorld(t)
	w.requires = map[string]map[string][]string{"mr-a": {"minecraft": {"[1.21,1.21.x]"}}}
	w.release(mr, "a", "1", 1)
	w.link("a")
	res, err := w.resolver().Resolve(context.Background(), testManifest(plain("a")), nil, []string{"a"})
	if err != nil || len(res.Warnings) != 1 || res.Warnings[0].Code != model.CodeIntegrity {
		t.Fatalf("warnings = %+v, %v", res.Warnings, err)
	}
}
