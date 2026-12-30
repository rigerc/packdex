package app

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

// The full life of an entry, with the manifest's comments surviving.
func TestAddUpdatePinRemove(t *testing.T) {
	w := standard(t)
	ctx := context.Background()
	res := w.add("waystones", "jei")
	if len(res.Entries) != 2 || res.Entries[0].Status != StatusAdded || len(res.Changes) != 3 {
		t.Fatalf("add = %+v", res)
	}
	p := w.pack()
	if got := p.Lock.Entries["jei"].Pairing; got != model.PairSHA1 {
		t.Fatalf("jei pairing = %s", got)
	}
	if p.Lock.Entries["balm"].Request != nil {
		t.Fatal("balm was not asked for")
	}

	_, _, err := w.d.Update(ctx, w.dir, nil, true, false)
	if err != nil {
		t.Fatalf("check without updates: %v", err)
	}
	newer := makeJar(t, "jei", "2")
	w.release(model.Modrinth, mrJEI, "2.0", newer)
	w.release(model.CurseForge, cfJEI, "2.0", newer)
	w.release(model.Modrinth, mrBalm, "2.0", makeJar(t, "balm", "2, a longer file")) // no CurseForge file yet
	before := w.both()
	check, _, err := w.d.Update(ctx, w.dir, nil, true, false)
	wantCode(t, err, model.CodeUpdatesFound)
	if len(check.Changes) != 2 || w.both() != before {
		t.Fatalf("check = %+v, wrote = %v", check, w.both() != before)
	}
	up, warnings, err := w.d.Update(ctx, w.dir, nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	p = w.pack()
	if p.Lock.Entries["jei"].Version != "2.0" || p.Lock.Entries["balm"].Version != "2.0" || len(up.Changes) != 2 {
		t.Fatalf("update = %+v", up)
	}
	if p.Lock.Entries["balm"].Pairing.Paired() || len(warnings) == 0 {
		t.Fatalf("an unmatched new file must drop the pairing with a warning: %s %v", p.Lock.Entries["balm"].Pairing, warnings)
	}

	pin, _, err := w.d.Pin(ctx, w.dir, "jei", "1.0", false)
	if err != nil || pin.Version != "1.0" {
		t.Fatalf("pin = %+v, %v", pin, err)
	}
	up, _, err = w.d.Update(ctx, w.dir, nil, false, false)
	if err != nil || len(up.Skipped) != 1 || w.pack().Lock.Entries["jei"].Version != "1.0" {
		t.Fatalf("pinned update = %+v, %v", up, err)
	}
	pin, _, err = w.d.Pin(ctx, w.dir, "jei", "", true)
	if err != nil || pin.Version != "1.0" || pin.Pin != "" {
		t.Fatalf("unpin = %+v, %v", pin, err)
	}
	pin, _, err = w.d.Pin(ctx, w.dir, "jei", "", false)
	if err != nil || pin.Pin != "1.0" {
		t.Fatalf("pin current = %+v, %v", pin, err)
	}

	rm, _, err := w.d.Remove(ctx, w.dir, []string{"waystones"})
	if err != nil || !slices.Equal(rm.Removed, []string{"balm", "waystones"}) {
		t.Fatalf("rm = %+v, %v", rm, err)
	}
	w.pack()
	for _, comment := range []string{"# My pack, keep this comment", "# trailing comment", "# the mods"} {
		if !strings.Contains(w.read("packdex.toml"), comment) {
			t.Fatalf("lost %q in\n%s", comment, w.read("packdex.toml"))
		}
	}
}

func TestAddCurseForgeOnlyReusesModrinthLibrary(t *testing.T) {
	w := standard(t)
	w.add("waystones")
	res := w.add("cfonly")
	p := w.pack()
	e := p.Lock.Entries["cfonly"]
	if e.Source != model.CurseForge || !slices.Equal(e.Dependencies, []string{"balm"}) || len(p.Lock.Entries) != 3 {
		t.Fatalf("add = %+v, entry = %+v", res, e)
	}
	if !strings.Contains(w.read("packdex.toml"), `cfonly = { source = "curseforge" }`) {
		t.Fatal(w.read("packdex.toml"))
	}
}

func TestAddWithModDexDown(t *testing.T) {
	w := standard(t)
	w.md.down = true
	w.add("jei", "waystones")
	if !w.d.Catalog.Degraded() || len(w.d.Catalog.Warnings()) != 1 {
		t.Fatalf("degraded = %v, warnings = %v", w.d.Catalog.Degraded(), w.d.Catalog.Warnings())
	}
	if got := w.pack().Lock.Entries["jei"].Pairing; got != model.PairSHA1 && got != model.PairPending {
		t.Fatalf("pairing = %s", got)
	}
}

func TestAddExisting(t *testing.T) {
	w := standard(t)
	w.add("waystones")
	res := w.add("balm")
	if res.Entries[0].Status != StatusPromoted || w.pack().Lock.Entries["balm"].Request == nil {
		t.Fatalf("promote = %+v", res)
	}
	before := w.both()
	for _, ref := range []string{"balm", "mr:balm", "cf:balm-cf", "https://modrinth.com/mod/balm"} {
		if res := w.add(ref); res.Entries[0].Status != StatusPresent || w.both() != before {
			t.Fatalf("%s: %+v", ref, res)
		}
	}
	var o AddOptions
	o.Refs, o.Source = []string{"balm"}, model.CurseForge
	res, _, err := w.d.Add(context.Background(), w.dir, o)
	if err != nil {
		t.Fatal(err)
	}
	e := w.pack().Lock.Entries["balm"]
	if res.Entries[0].Status != StatusSwitched || e.Source != model.CurseForge || !strings.Contains(w.read("packdex.toml"), `curseforge = "balm-cf"`) {
		t.Fatalf("switch = %+v %+v\n%s", res, e, w.read("packdex.toml"))
	}
}

func TestAddDoesNotTakeANamesake(t *testing.T) {
	w := standard(t)
	// jei has no 1.21.1 file on Modrinth; another mod on CurseForge is also
	// called waystones.
	w.project(model.CurseForge, "99", "waystones", model.TypeMod)
	w.release(model.CurseForge, "99", "9.0", makeJar(t, "other", "x"))
	w.mr.releases[mrWay] = nil
	before := w.both()
	_, _, err := w.d.Add(context.Background(), w.dir, AddOptions{Refs: []string{"waystones"}})
	wantCode(t, err, model.CodeNoVersion)
	if w.both() != before {
		t.Fatal("a failed add wrote")
	}
}

func TestAddFailuresWriteNothing(t *testing.T) {
	w := standard(t)
	for name, c := range map[string]struct {
		o    AddOptions
		code model.Code
	}{
		"unknown":     {AddOptions{Refs: []string{"jei", "nope"}}, model.CodeNotFound},
		"wrong type":  {AddOptions{Refs: []string{"jei"}, Type: model.TypeShader}, model.CodeNotFound},
		"bad pin":     {AddOptions{Refs: []string{"jei"}, Pin: "7"}, model.CodeNoVersion},
		"two pins":    {AddOptions{Refs: []string{"jei", "balm"}, Pin: "1.0"}, model.CodeUsage},
		"http":        {AddOptions{Refs: []string{"http://example.com/a.jar"}}, model.CodeUsage},
		"missing jar": {AddOptions{Refs: []string{"no.jar"}}, model.CodeNotFound},
	} {
		before := w.both()
		_, _, err := w.d.Add(context.Background(), w.dir, c.o)
		if model.CodeOf(err) != c.code || w.both() != before {
			t.Errorf("%s: %v, wrote = %v", name, err, w.both() != before)
		}
	}
}

// A long list must not have to be corrected one name at a time.
func TestAddReportsEveryBadRef(t *testing.T) {
	w := standard(t)
	before := w.both()
	asked := 0
	_, _, err := w.d.Add(context.Background(), w.dir, AddOptions{
		Refs: []string{"jei", "nope", "https://example.com/?token=s3cret", "http://example.com/a.jar?token=s3cret", "balm", "a b", "no.jar"},
		Choose: func(string, []string) (string, error) {
			asked++
			return "", codedErr(model.CodeAmbiguous)
		},
	})
	var me *model.Error
	if !errors.As(err, &me) || me.Code != model.CodeNotFound || len(me.Entries) != 5 || w.both() != before || asked != 0 {
		t.Fatalf("err = %+v, asked %d, wrote %v", err, asked, w.both() != before)
	}
	for i, want := range []string{"nope: ", "example.com/: ", "an address: ", "a b: ", "no.jar: "} {
		if !strings.HasPrefix(me.Entries[i], want) || strings.Contains(me.Entries[i], "s3cret") {
			t.Errorf("entry %d = %q, want %q...", i, me.Entries[i], want)
		}
	}
	if !strings.HasPrefix(me.Message, "5 of 7 ") || !strings.Contains(me.Hint, "Nothing was added") {
		t.Errorf("got %q, %q", me.Message, me.Hint)
	}

	// An outage is not a wrong name.
	w.md.down = true
	w.mr.down = codedErr(model.CodeNetwork)
	w.restart()
	if _, _, err := w.d.Add(context.Background(), w.dir, AddOptions{Refs: []string{"nope", "jei"}}); model.CodeOf(err) != model.CodeNetwork {
		t.Errorf("during an outage: %v", err)
	}
}

func TestAddDryRunAndPolicy(t *testing.T) {
	w := standard(t)
	before := w.both()
	var o AddOptions
	o.Refs, o.DryRun = []string{"waystones"}, true
	res, _, err := w.d.Add(context.Background(), w.dir, o)
	if err != nil || len(res.Changes) != 2 || w.both() != before {
		t.Fatalf("dry run = %+v, %v", res, err)
	}
	o = AddOptions{Refs: []string{"shade"}, Side: model.SideClient, Optional: true}
	if _, _, err := w.d.Add(context.Background(), w.dir, o); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(w.read("packdex.toml"), "[shaders]\nshade = { side = \"client\", optional = true }") {
		t.Fatal(w.read("packdex.toml"))
	}
}

func TestAddFiles(t *testing.T) {
	w := standard(t)
	outside := filepath.Join(t.TempDir(), "Mine-1.0.jar")
	jarData := makeJar(t, "mine", "1")
	if err := os.WriteFile(outside, jarData, 0o600); err != nil {
		t.Fatal(err)
	}

	var o AddOptions
	o.Refs, o.DryRun = []string{outside}, true
	if _, _, err := w.d.Add(context.Background(), w.dir, o); err != nil || w.read("jars/Mine-1.0.jar") != "" {
		t.Fatalf("dry run copied the jar: %v", err)
	}
	w.add(outside)
	e := w.pack().Lock.Entries["mine"]
	if e.Source != model.Local || e.File().Path != "jars/Mine-1.0.jar" || w.read("jars/Mine-1.0.jar") != string(jarData) {
		t.Fatalf("local = %+v", e)
	}

	w.files["/dl/direct.jar"] = makeJar(t, "direct", "1")
	sum := sha512.Sum512(w.files["/dl/direct.jar"])
	w.add("https://example.com/dl/direct.jar")
	e = w.pack().Lock.Entries["direct"]
	if e.Source != model.URL || e.File().Hashes.SHA512 != hex.EncodeToString(sum[:]) {
		t.Fatalf("url = %+v", e)
	}

	w.files["/repos/me/fork/releases"] = []byte(`[{"id":1,"tag_name":"v1","published_at":"2026-01-01T00:00:00Z",
		"assets":[{"name":"fork.jar","state":"uploaded","size":0,"browser_download_url":"https://github.com/me/fork/releases/download/v1/fork.jar"}]}]`)
	w.files["/me/fork/releases/download/v1/fork.jar"] = makeJar(t, "fork", "1")
	w.add("https://github.com/me/fork")
	e = w.pack().Lock.Entries["fork"]
	if e.Source != model.GitHub || e.Version != "v1" {
		t.Fatalf("github = %+v", e)
	}
	before := w.both()
	for _, ref := range []string{outside, "https://example.com/dl/direct.jar", "https://github.com/me/fork"} {
		if res := w.add(ref); res.Entries[0].Status != StatusPresent || w.both() != before {
			t.Fatalf("%s: %+v", ref, res)
		}
	}
}

func TestAddAmbiguous(t *testing.T) {
	choices := []string{"mr:jei", "cf:jei"}
	err := &model.Error{Code: model.CodeAmbiguous, Message: "two", Hint: "", Entries: choices, Err: nil}
	if got := choicesOf(err); !slices.Equal(got, choices) {
		t.Fatalf("choices = %v", got)
	}
}

func TestParseRef(t *testing.T) {
	dir := t.TempDir()
	for in, want := range map[string]ref{
		"jei":       {kind: refPlatform, value: "jei"},
		"cf:238222": {kind: refPlatform, source: model.CurseForge, value: "238222"},
		"MR:sodium": {kind: refPlatform, source: model.Modrinth, value: "sodium"},
		"https://modrinth.com/shader/x/version/1.2":                 {kind: refPlatform, source: model.Modrinth, value: "x", typ: model.TypeShader, pin: "1.2"},
		"https://www.curseforge.com/minecraft/mc-mods/jei/files/55": {kind: refPlatform, source: model.CurseForge, value: "jei", typ: model.TypeMod, pin: "55"},
		"https://cdn.modrinth.com/data/abc/versions/def/x.jar":      {kind: refPlatform, source: model.Modrinth, value: "abc", pin: "def"},
		"https://github.com/o/r/releases/tag/v1":                    {kind: refGitHub, value: "o/r", tag: "v1"},
		"https://github.com/o/r/releases/download/v1/r.jar":         {kind: refGitHub, value: "o/r", tag: "v1", assetName: "r.jar"},
		"https://example.com/a.jar":                                 {kind: refURL, value: "https://example.com/a.jar"},
	} {
		got, err := parseRef(dir, in)
		if err != nil || got != want {
			t.Errorf("%s = %+v, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "a b", "https://modrinth.com/", "https://www.curseforge.com/minecraft/modpacks/x", "./nothing"} {
		if _, err := parseRef(dir, in); err == nil {
			t.Errorf("%q was accepted", in)
		}
	}
}
