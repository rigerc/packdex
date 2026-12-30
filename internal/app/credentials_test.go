package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/secrets"
	"github.com/rigerc/packdex/internal/userconfig"
)

func TestLoadCredentials(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	stored := &secrets.Memory{}
	for _, name := range []string{"curseforge_api_key", "github_token"} {
		if err := stored.Set(ctx, name, "keyring-"+name); err != nil {
			t.Fatal(err)
		}
	}
	for name, tt := range map[string]struct {
		store      secrets.Store
		curseforge string
		warnings   int
	}{
		"keyring":    {stored, "keyring-curseforge_api_key", 0},
		"no keyring": {secrets.None{}, "", 0},
		"locked":     {&secrets.Memory{Err: secrets.ErrTimeout}, "", 1},
	} {
		t.Run(name, func(t *testing.T) {
			var cfg userconfig.Config
			cfg.Credentials.GitHubToken = "env"
			warnings := LoadCredentials(ctx, &cfg, tt.store)
			if len(warnings) != tt.warnings || cfg.Credentials.CurseForgeAPIKey != tt.curseforge {
				t.Errorf("got %+v %v", cfg.Credentials, warnings)
			}
			// The environment wins, and a missing one stays empty.
			if cfg.Credentials.GitHubToken != "env" || cfg.Credentials.ModDexToken != "" {
				t.Errorf("got %+v", cfg.Credentials)
			}
		})
	}
}

func TestMoveCredentialOutOfConfig(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const old = "format = 1\n[credentials]\ngithub_token = 's3cret'\n"
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := userconfig.Load(path, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	d, err := NewDeps("test", cfg, path, Endpoints{})
	if err != nil {
		t.Fatal(err)
	}
	read := func() string {
		data, err := os.ReadFile(path) //nolint:gosec // test file
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	warnings := d.CredentialsInFile()
	if len(warnings) != 1 || warnings[0].Code != WarnCredentialInConfig || strings.Contains(warnings[0].Message, "s3cret") {
		t.Fatalf("got %v", warnings)
	}

	// The file keeps the only copy until the keyring has the new one.
	d.Secrets = &secrets.Memory{Err: errors.New("broken")}
	for _, value := range []string{"n3w", ""} {
		_, err = d.ConfigSet(ctx, "github_token", value)
		wantCode(t, err, model.CodeKeyring)
	}
	d.Secrets = secrets.None{}
	_, err = d.ConfigSet(ctx, "github_token", "n3w")
	wantCode(t, err, model.CodeKeyring)
	var refused *model.Error
	if !errors.As(err, &refused) || !strings.Contains(refused.Hint, "GITHUB_TOKEN") || strings.Contains(err.Error(), "n3w") || read() != old {
		t.Fatalf("got %v and %s", err, read())
	}
	store := &secrets.Memory{}
	d.Secrets = store
	_, err = d.ConfigSet(ctx, "github_token", "n3w\n[mods]")
	wantCode(t, err, model.CodeUsage)

	if _, err := d.ConfigSet(ctx, "github_token", "n3w"); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Get(ctx, "github_token"); got != "n3w" || err != nil || strings.Contains(read(), "github_token") {
		t.Fatalf("got %q %v and %s", got, err, read())
	}
	if warnings := d.CredentialsInFile(); len(warnings) != 0 {
		t.Fatalf("still warns: %v", warnings)
	}
}
