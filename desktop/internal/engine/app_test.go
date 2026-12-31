package engine

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rigerc/packdex/internal/app"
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
