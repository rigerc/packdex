package resolve

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

func accepting(w *world, versions ...string) func(keys ...string) Result {
	return func(keys ...string) Result {
		w.t.Helper()
		m := testManifest(plain(keys...))
		m.AcceptMinecraft = versions
		return resolveOK(w.t, w.resolver(), m, nil)
	}
}

func TestAcceptMinecraft(t *testing.T) {
	tests := []struct {
		name      string
		setup     func(w *world)
		source    model.Source
		version   string
		minecraft string
	}{
		{name: "exact beats a newer nearby file", setup: func(w *world) {
			w.release(mr, "a", "1", 1)
			w.release(mr, "a", "2", 2).Minecraft = []string{"1.21"}
		}, source: mr, version: "1", minecraft: ""},
		{name: "exact on the second source beats nearby on the first", setup: func(w *world) {
			w.release(mr, "a", "2", 2).Minecraft = []string{"1.21"}
			w.release(cf, "a", "1", 1)
		}, source: cf, version: "1", minecraft: ""},
		{name: "the order of the list counts, not the date", setup: func(w *world) {
			w.release(mr, "a", "1", 1).Minecraft = []string{"1.21"}
			w.release(mr, "a", "2", 2).Minecraft = []string{"1.21.3"}
		}, source: mr, version: "1", minecraft: "1.21"},
		{name: "last of the list", setup: func(w *world) {
			w.release(mr, "a", "2", 2).Minecraft = []string{"1.21.3"}
		}, source: mr, version: "2", minecraft: "1.21.3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld(t)
			tt.setup(w)
			res := accepting(w, "1.21", "1.21.3")("a")
			e := res.Lock.Entries["a"]
			if e.Source != tt.source || e.Version != tt.version || e.Minecraft != tt.minecraft {
				t.Errorf("entry = %+v", e)
			}
			warned := slices.ContainsFunc(res.Warnings, func(x model.Warning) bool { return x.Code == WarnOtherMinecraft })
			if warned != (tt.minecraft != "") {
				t.Errorf("warnings = %v", res.Warnings)
			}
		})
	}
}

func TestAcceptMinecraftDependencyAndPairing(t *testing.T) {
	w := newWorld(t)
	w.release(mr, "a", "1", 1, platform.Dependency{Kind: platform.DependencyRequired, ProjectID: "mr-lib", VersionID: ""})
	w.release(mr, "lib", "1", 1).Minecraft = []string{"1.21"}
	w.release(cf, "lib", "1", 1).Minecraft = []string{"1.21"}
	w.link("lib")
	first := accepting(w, "1.21")("a")
	lib := first.Lock.Entries["lib"]
	if lib.Minecraft != "1.21" || lib.Pairing != model.PairSize || first.Lock.Entries["a"].Minecraft != "" {
		t.Fatalf("lib = %+v", lib)
	}

	// Updating returns to an exact file, also to an older one.
	w.release(mr, "lib", "0", 0)
	m := testManifest(plain("a"))
	m.AcceptMinecraft = []string{"1.21"}
	res := resolveOK(t, w.resolver(), m, first.Lock, "lib")
	if e := res.Lock.Entries["lib"]; e.Version != "0" || e.Minecraft != "" {
		t.Fatalf("lib = %+v", e)
	}
	// So does the same file once it is tagged for the pack's version.
	w.mr.releases["mr-lib"] = w.mr.releases["mr-lib"][:1]
	w.mr.releases["mr-lib"][0].Minecraft = []string{"1.21", mc}
	res = resolveOK(t, w.resolver(), m, first.Lock, "lib")
	if e := res.Lock.Entries["lib"]; e.Version != "1" || e.Minecraft != "" {
		t.Fatalf("lib = %+v", e)
	}
}

func TestAcceptMinecraftFailures(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	w.release(mr, "a", "1", 1).Minecraft = []string{"1.21"}
	w.requires["mr-a"] = map[string][]string{"minecraft": {"[1.20,1.20.6]"}}
	m := testManifest(plain("a"))
	m.AcceptMinecraft = []string{"1.21"}
	// The jar has the last word.
	if _, err := w.resolver().Resolve(ctx, m, nil, nil); model.CodeOf(err) != model.CodeLoaderUnsatisfied {
		t.Errorf("refusing jar: %v", err)
	}
	m.AcceptMinecraft = []string{"1.20.4"}
	_, err := w.resolver().Resolve(ctx, m, nil, nil)
	if model.CodeOf(err) != model.CodeNoVersion || !strings.Contains(err.Error(), "1.21 (neoforge)") || !strings.Contains(err.Error(), "accept_minecraft (1.20.4)") {
		t.Errorf("no file at all: %v", err)
	}
}

func TestAcceptMinecraftAsksNothingMoreForExactFiles(t *testing.T) {
	calls := func(versions ...string) int {
		w := newWorld(t)
		w.release(mr, "a", "1", 1)
		accepting(w, versions...)("a")
		return w.mr.calls + w.cf.calls
	}
	if without, with := calls(), calls("1.21", "1.20.6"); with != without {
		t.Errorf("%d requests instead of %d", with, without)
	}
}

// The loader tags that fit follow the pack's version, not the accepted one.
func TestAcceptMinecraftLoaders(t *testing.T) {
	forge := func(minecraft string) platform.Release {
		var r platform.Release
		r.Version, r.File.FileID, r.Minecraft, r.Loaders = "1", "1", []string{minecraft}, []string{"forge"}
		return r
	}
	rule := func(minecraft, pack string) Rule {
		return Rule{Minecraft: minecraft, Pack: pack, Loader: model.LoaderNeoForge, Type: model.TypeMod, Channel: "", Pin: ""}
	}
	if _, err := ChooseRelease([]platform.Release{forge("1.20")}, rule("1.20", "1.20.1")); err != nil {
		t.Errorf("1.20 forge file in a 1.20.1 pack: %v", err)
	}
	if _, err := ChooseRelease([]platform.Release{forge("1.20.1")}, rule("1.20.1", "1.21.1")); model.CodeOf(err) != model.CodeNoVersion {
		t.Errorf("1.20.1 forge file in a 1.21.1 pack: %v", err)
	}
}
