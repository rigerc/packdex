package app

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/resolve"
)

// needyJar is a mod jar that requires another mod.
func needyJar(t *testing.T, modID, needs, rng string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	out, err := w.Create("META-INF/neoforge.mods.toml")
	if err != nil {
		t.Fatal(err)
	}
	body := "[[mods]]\nmodId = \"" + modID + "\"\nversion = \"1.0\"\n[[dependencies." + modID + "]]\nmodId = \"" + needs + "\"\nversionRange = \"" + rng + "\"\n"
	if _, err := out.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func codes(warnings []model.Warning) []model.Code {
	var out []model.Code
	for _, w := range warnings {
		if w.Code == resolve.WarnModMissing || w.Code == resolve.WarnModVersion {
			out = append(out, w.Code)
		}
	}
	return out
}

func TestModProblems(t *testing.T) {
	ctx := context.Background()
	w := standard(t)
	w.write("addon.jar", needyJar(t, "addon", "jei", "[2,)"))
	add := func(ref string) []model.Warning {
		t.Helper()
		_, warnings, err := w.d.Add(ctx, w.dir, AddOptions{Refs: []string{ref}})
		if err != nil {
			t.Fatal(err)
		}
		return warnings
	}

	// A local jar says what it needs although no platform does.
	if got := codes(add("addon.jar")); !slices.Equal(got, []model.Code{resolve.WarnModMissing}) {
		t.Fatalf("add = %v", got)
	}
	// What is already known is not repeated.
	if got := codes(add("balm")); len(got) != 0 {
		t.Fatalf("add of something else = %v", got)
	}
	audit := func() AuditResult {
		t.Helper()
		res, _, err := w.d.Audit(ctx, w.dir, false)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	missing := func(f Finding) bool { return f.Key == "addon" && f.Kind == FindModMissing }
	if res := audit(); !slices.ContainsFunc(res.Findings, missing) || len(res.Unread) != 0 || res.Unlisted {
		t.Fatalf("audit = %+v", res)
	}
	_, _, err := w.d.Audit(ctx, w.dir, true)
	wantCode(t, err, model.CodeStrict)

	// Another folder installs the pack as locked and is told as well.
	q := request(t.TempDir())
	q.Source, q.To = w.dir, t.TempDir()
	if _, warnings, err := w.d.Install(ctx, q); err != nil || len(codes(warnings)) != 1 {
		t.Fatalf("install = %v, %v", warnings, err)
	}

	// jei 1.0 has no version in its metadata, so it may be any.
	if got := codes(add("jei")); len(got) != 0 {
		t.Fatalf("with jei = %v", got)
	}
	w.release(model.Modrinth, mrJEI, "1.1", needyJar(t, "jei", "neoforge", "[21,)"))
	_, warnings, err := w.d.Update(ctx, w.dir, nil, false, false)
	if err != nil || !slices.Equal(codes(warnings), []model.Code{resolve.WarnModVersion}) {
		t.Fatalf("update = %v, %v", warnings, err)
	}
	_, warnings, err = w.d.Remove(ctx, w.dir, []string{"jei"})
	if err != nil || !slices.Equal(codes(warnings), []model.Code{resolve.WarnModMissing}) {
		t.Fatalf("rm = %v, %v", warnings, err)
	}

	// Jars that the lock does not list may have anything.
	w.write("files/common/mods/extra.jar", []byte("x"))
	if res := audit(); slices.ContainsFunc(res.Findings, missing) || !res.Unlisted {
		t.Fatalf("audit with plain jars = %+v", res)
	}
}

func TestWronglyReadRequirementsAreReadAgain(t *testing.T) {
	ctx := context.Background()
	w := standard(t)
	w.write("addon.jar", needyJar(t, "addon", "gone", "[2,)"))
	w.add("addon.jar", "jei")

	// An older packdex dropped requirements it could not parse, but did think
	// it had read the jar: its nested mods are known.
	p := w.pack()
	e := p.Lock.Entries["addon"]
	e.Requirements, e.NestedMods = nil, map[string]string{}
	p.Lock.Entries["addon"] = e
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	res, _, err := w.d.Audit(ctx, w.dir, false)
	if err != nil || !slices.ContainsFunc(res.Findings, func(f Finding) bool { return f.Kind == FindModMissing && f.Key == "addon" }) {
		t.Fatalf("audit = %+v, %v", res, err)
	}
}

func TestVersion1LockIsFilledFromTheCache(t *testing.T) {
	ctx := context.Background()
	w := standard(t)
	w.write("addon.jar", needyJar(t, "addon", "gone", "[2,)"))
	w.add("addon.jar", "jei")

	// An older packdex knew neither versions nor nested jars.
	p := w.pack()
	for key, e := range p.Lock.Entries {
		e.Mods, e.NestedMods, e.Requirements = map[string]string{key: ""}, nil, nil
		p.Lock.Entries[key] = e
	}
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	_, warnings, err := w.d.Add(ctx, w.dir, AddOptions{Refs: []string{"balm"}})
	if err != nil || !slices.Equal(codes(warnings), []model.Code{resolve.WarnModMissing}) {
		t.Fatalf("add = %v, %v", warnings, err)
	}
	if left := resolve.Unread(w.pack().Lock); len(left) != 0 {
		t.Fatalf("still unread: %v", left)
	}

	// Without the jar there is nothing to say, and nothing is downloaded.
	p = w.pack()
	e := p.Lock.Entries["jei"]
	e.NestedMods = nil
	p.Lock.Entries["jei"] = e
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(w.d.cacheDir); err != nil {
		t.Fatal(err)
	}
	res, _, err := w.d.Audit(ctx, w.dir, false)
	if err != nil || !slices.Equal(res.Unread, []string{"jei"}) || slices.ContainsFunc(res.Findings, func(f Finding) bool { return f.Kind == FindModMissing }) {
		t.Fatalf("audit = %+v, %v", res, err)
	}
	if !strings.Contains(w.read("packdex.lock"), `"addon"`) {
		t.Fatal("audit changed the lock")
	}
}
