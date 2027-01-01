package engine

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/secrets"
	"github.com/rigerc/packdex/internal/userconfig"
)

func testEngine(t *testing.T, config string) *App {
	t.Helper()
	for _, name := range []string{"CURSEFORGE_API_KEY", "MODRINTH_TOKEN", "MODDEX_TOKEN", "GITHUB_TOKEN"} {
		t.Setenv(name, "")
	}
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	return &App{
		session: app.NewSession("test", path, app.Endpoints{}), cfg: userconfig.Config{}, cfgPath: path,
		secrets: &secrets.Memory{},
	}
}

// A key saved with the command line counts here too.
func TestCredentialsComeFromTheKeyring(t *testing.T) {
	a := testEngine(t, "format = 1\n")
	if _, err := a.ConfigSet(t.Context(), "credentials.curseforge_api_key", "key"); err != nil {
		t.Fatal(err)
	}
	cfg, warnings, err := a.configWithCredentials(t.Context())
	if err != nil || len(warnings) != 0 || cfg.Credentials.CurseForgeAPIKey != "key" {
		t.Errorf("key set: %v, %v %v", cfg.Credentials.CurseForgeAPIKey != "", warnings, err)
	}
}

// A config.toml that is not valid is told, but the packs still show.
func TestBrokenConfig(t *testing.T) {
	a := testEngine(t, "format = [\n")
	if _, err := a.ConfigGet("player_name"); err == nil {
		t.Error("ConfigGet: no error")
	}
	if _, err := a.ConfigSet(t.Context(), "player_name", "Steve"); err == nil {
		t.Error("ConfigSet: no error")
	}
	if _, _, err := a.Play(t.Context(), app.PlayRequest{WorkDir: t.TempDir()}); err == nil {
		t.Error("Play: no error")
	}
	if _, err := a.deps(); err != nil {
		t.Error(err)
	}
}

const testManifest = `format = 1
name = "Test"
version = "1.0"
minecraft = "1.21.1"

[loader]
name = "neoforge"
version = "21.1.1"

[mods]
jei = { modrinth = "AAAAAAAA" }
`

func testPack(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "packdex.toml"), []byte(testManifest), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestEditPackWritesTheManifest(t *testing.T) {
	a := testEngine(t, "format = 1\n")
	dir := testPack(t)
	name := "Renamed"
	res, err := a.EditPack(app.EditPackRequest{WorkDir: dir, Name: &name})
	if err != nil || !res.Changed || res.Name != "Renamed" {
		t.Fatalf("EditPack = %+v, %v", res, err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "packdex.toml")) // #nosec G304 -- the test pack
	if err != nil || !strings.Contains(string(data), `name = "Renamed"`) || !strings.Contains(string(data), `jei = { modrinth = "AAAAAAAA" }`) {
		t.Errorf("packdex.toml = %s, %v", data, err)
	}
	if ov, err := a.Overview(dir); err != nil || ov.Name != "Renamed" {
		t.Errorf("Overview = %+v, %v", ov, err)
	}
}

func TestEditEntryWritesTheManifestWithoutTheNetwork(t *testing.T) {
	a := testEngine(t, "format = 1\n")
	dir := testPack(t)
	client, optional := model.SideClient, true
	res, warnings, err := a.EditEntry(t.Context(), app.EditEntryRequest{WorkDir: dir, Key: "jei", Side: &client, Optional: &optional})
	if err != nil || !res.Changed || len(warnings) != 0 {
		t.Fatalf("EditEntry = %+v, %v, %v", res, warnings, err)
	}
	list, _, err := a.List(app.ListRequest{WorkDir: dir})
	if err != nil || len(list.Entries) != 1 || list.Entries[0].Side != model.SideClient || !list.Entries[0].Optional {
		t.Errorf("List = %+v, %v", list, err)
	}
	if _, _, err := a.EditEntry(t.Context(), app.EditEntryRequest{WorkDir: dir, Key: "nope", Side: &client}); model.CodeOf(err) != model.CodeNotFound {
		t.Errorf("unknown key: %v", err)
	}
}

// A check of a pack with nothing to update is no error.
func TestNormalizeCheckResultPreservesUpdatesAndUnrelatedErrors(t *testing.T) {
	updates := app.UpdateResult{Check: true, Skipped: []app.Skipped{{Key: "mod", Reason: "pinned"}}}
	warnings := []model.Warning{{Code: model.CodeNetwork, Message: "fallback"}}
	got, gotWarnings, err := normalizeCheckResult(updates, warnings, &model.Error{Code: model.CodeUpdatesFound, Message: "updates"})
	if err != nil || !reflect.DeepEqual(got, updates) || !reflect.DeepEqual(gotWarnings, warnings) {
		t.Fatalf("updates found = %+v, %v, %v", got, gotWarnings, err)
	}
	versions := app.VersionsResult{Check: true, LoaderName: "neoforge"}
	gotVersions, gotWarnings, err := normalizeCheckResult(versions, warnings, &model.Error{Code: model.CodeUpdatesFound, Message: "versions"})
	if err != nil || !reflect.DeepEqual(gotVersions, versions) || !reflect.DeepEqual(gotWarnings, warnings) {
		t.Fatalf("version updates found = %+v, %v, %v", gotVersions, gotWarnings, err)
	}

	failure := errors.New("offline")
	got, gotWarnings, err = normalizeCheckResult(updates, warnings, failure)
	if err != failure || !reflect.DeepEqual(got, updates) || !reflect.DeepEqual(gotWarnings, warnings) {
		t.Fatalf("unrelated error = %+v, %v, %v", got, gotWarnings, err)
	}
}

func TestUpdateCheckOfAPackWithoutEntries(t *testing.T) {
	a := testEngine(t, "format = 1\n")
	dir := t.TempDir()
	empty := strings.Replace(testManifest, `jei = { modrinth = "AAAAAAAA" }`, "", 1)
	if err := os.WriteFile(filepath.Join(dir, "packdex.toml"), []byte(empty), 0o600); err != nil {
		t.Fatal(err)
	}
	res, _, err := a.Update(t.Context(), dir, nil, true, false)
	if err != nil || !res.Check || len(res.Changes) != 0 {
		t.Errorf("Update check = %+v, %v", res, err)
	}
}
