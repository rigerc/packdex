package app

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

// ported publishes a version of a project for another Minecraft version.
func (w *world) ported(projectID, version, minecraft string, data []byte) {
	w.t.Helper()
	w.release(model.Modrinth, projectID, version, data)
	w.mr.releases[projectID][0].Minecraft = []string{minecraft}
}

func (w *world) move(q VersionsRequest) (VersionsResult, []model.Warning, error) {
	w.t.Helper()
	w.restart()
	q.WorkDir = w.dir
	return w.d.UpdateVersions(context.Background(), q)
}

func kinds(res VersionsResult) string {
	var out []string
	for _, b := range res.Blocked {
		out = append(out, b.Key+" "+b.Kind)
	}
	return strings.Join(out, ", ")
}

func TestUpdateVersions(t *testing.T) {
	w := standard(t)
	w.add("jei", "waystones")
	w.ported(mrJEI, "2.0", "1.21.4", makeJar(t, "jei", "2"))
	w.ported(mrBalm, "2.0", "1.21.4", makeJar(t, "balm", "2"))
	before := w.both()

	// waystones has no file, which is found without giving up on jei.
	q := VersionsRequest{Minecraft: "1.21.4", Check: true}
	res, _, err := w.move(q)
	wantCode(t, err, model.CodeNoVersion)
	if kinds(res) != "waystones missing" || !slices.ContainsFunc(res.Changes, func(c Change) bool { return c.Key == "jei" && c.To == "2.0" }) {
		t.Fatalf("check = %+v", res)
	}
	q.Check = false
	_, _, err = w.move(q)
	wantCode(t, err, model.CodeNoVersion)

	// Checking with --drop-missing says that it would work.
	q.Check, q.DropMissing = true, true
	res, _, err = w.move(q)
	wantCode(t, err, model.CodeUpdatesFound)
	if !slices.Equal(res.Dropped, []string{"waystones"}) || len(res.Blocked) != 0 {
		t.Fatalf("check with drop = %+v", res)
	}
	if w.both() != before {
		t.Fatal("wrote without being allowed to")
	}

	q.Check = false
	res, warnings, err := w.move(q)
	if err != nil || res.Minecraft != (VersionChange{From: "1.21.1", To: "1.21.4"}) || res.Loader.To != "21.4.161" || len(warnings) == 0 {
		t.Fatalf("update = %+v, %v, %v", res, warnings, err)
	}
	p := w.pack()
	if _, ok := p.Manifest.Mods["waystones"]; ok || len(p.Lock.Entries) != 1 || p.Lock.Entries["jei"].Version != "2.0" || p.Lock.Minecraft != "1.21.4" {
		t.Fatalf("lock = %+v", p.Lock)
	}
	if !strings.Contains(string(p.Source), "# My pack") {
		t.Fatal("comments are gone")
	}
	res, _, err = w.move(q)
	if err != nil || res.Minecraft.From != res.Minecraft.To || len(res.Changes) != 0 {
		t.Fatalf("again = %+v, %v", res, err)
	}
}

func TestUpdateVersionsWhatIsNotDropped(t *testing.T) {
	w := standard(t)
	w.add("jei", "waystones")
	if _, _, err := w.d.Pin(context.Background(), w.dir, "jei", "", false); err != nil {
		t.Fatal(err)
	}
	// waystones has a file, but the balm that it needs does not.
	w.ported(mrWay, "2.0", "1.21.4", makeJar(t, "waystones", "2"))
	w.mr.releases[mrWay][0].Dependencies = w.mr.releases[mrWay][1].Dependencies
	w.ported(mrJEI, "2.0", "1.21.4", makeJar(t, "jei", "2"))
	before := w.both()
	res, _, err := w.move(VersionsRequest{Minecraft: "1.21.4", DropMissing: true})
	wantCode(t, err, model.CodeNoVersion)
	if kinds(res) != "jei pinned, waystones dependency" || len(res.Dropped) != 0 || w.both() != before {
		t.Fatalf("update = %+v", res)
	}
	// The same when balm is in the manifest too.
	w.add("balm")
	before = w.both()
	res, _, err = w.move(VersionsRequest{Minecraft: "1.21.4", DropMissing: true})
	wantCode(t, err, model.CodeNoVersion)
	if kinds(res) != "jei pinned, waystones dependency" || !slices.Equal(res.Dropped, []string{"balm"}) || w.both() != before {
		t.Fatalf("update = %+v", res)
	}
}

func TestUpdateVersionsWarnsAboutMods(t *testing.T) {
	w := standard(t)
	w.write("addon.jar", needyJar(t, "addon", "waystones", "[1,)"))
	w.add("waystones", "addon.jar")
	res, warnings, err := w.move(VersionsRequest{Minecraft: "1.21.4", DropMissing: true})
	if err != nil || !slices.Equal(res.Dropped, []string{"waystones"}) || len(codes(warnings)) != 1 {
		t.Fatalf("update = %+v, %v, %v", res, warnings, err)
	}
}

func TestUpdateVersionsFailures(t *testing.T) {
	w := standard(t)
	w.add("jei")
	before := w.both()
	for name, tt := range map[string]struct {
		q    VersionsRequest
		code model.Code
	}{
		"not a release":  {VersionsRequest{Minecraft: "24w10a"}, model.CodeUsage},
		"other line":     {VersionsRequest{Minecraft: "1.21.4", LoaderVersion: "21.1.5"}, model.CodeUsage},
		"no loader":      {VersionsRequest{Minecraft: "1.21.9"}, model.CodeNoVersion},
		"loader of line": {VersionsRequest{LoaderVersion: "21.4.161"}, model.CodeUsage},
	} {
		if _, _, err := w.move(tt.q); model.CodeOf(err) != tt.code {
			t.Errorf("%s: %v", name, err)
		}
	}
	// An outage must not look like a missing file.
	w.mr.down = codedErr(model.CodeNetwork)
	res, _, err := w.move(VersionsRequest{Minecraft: "1.21.4", DropMissing: true})
	wantCode(t, err, model.CodeNetwork)
	if len(res.Blocked)+len(res.Dropped) != 0 || w.both() != before {
		t.Fatalf("outage = %+v", res)
	}
	w.mr.down = nil

	// The loader alone.
	res, _, err = w.move(VersionsRequest{LoaderVersion: LatestLoader})
	if err != nil || res.Loader.To != "21.1.269" || w.pack().Manifest.Loader.Version != "21.1.269" || w.pack().Manifest.Minecraft != "1.21.1" {
		t.Fatalf("loader = %+v, %v", res, err)
	}
}

// Every jar that refuses the new version is named, not only the first.
func TestUpdateVersionsNamesAllRefusingJars(t *testing.T) {
	w := standard(t)
	w.add("jei", "balm")
	for id, slug := range map[string]string{mrJEI: "jei", mrBalm: "balm"} {
		w.ported(id, "2.0", "1.21.4", needyJar(t, slug, "minecraft", "[1.21.1]"))
	}
	_, _, err := w.move(VersionsRequest{Minecraft: "1.21.4"})
	wantCode(t, err, model.CodeLoaderUnsatisfied)
	if !strings.Contains(err.Error(), "2 requirements") {
		t.Fatalf("error = %v", err)
	}
	if _, warnings, err := w.move(VersionsRequest{Minecraft: "1.21.4", Force: true}); err != nil || len(warnings) < 2 {
		t.Fatalf("forced = %v, %v", warnings, err)
	}
}
