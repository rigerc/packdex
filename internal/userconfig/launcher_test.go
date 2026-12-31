package userconfig

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func TestLoadLaunchers(t *testing.T) {
	dir := t.TempDir()
	path := write1(t, "format = 1\n"+
		"[launchers.prism]\ncommand = [\"flatpak\", \"run\", \"org.prismlauncher.PrismLauncher\"]\ndir = '"+dir+"'\n"+
		"[launchers.pandora]\ndir = '"+dir+"'\n")
	cfg, err := Load(path, noEnv)
	if err != nil {
		t.Fatal(err)
	}
	prism := cfg.Launchers["prism"]
	if len(prism.Command) != 3 || prism.Command[0] != "flatpak" || prism.Dir != dir {
		t.Fatalf("prism = %+v", prism)
	}
	if got := cfg.Launchers["pandora"]; len(got.Command) != 0 || got.Dir != dir {
		t.Fatalf("pandora = %+v", got)
	}
	if _, ok := cfg.Launchers["cmd-launcher"]; ok {
		t.Fatal("unset launcher present")
	}

	refused := map[string]string{
		"unknown launcher":  "[launchers.other]\ndir = '" + dir + "'\n",
		"relative dir":      "[launchers.prism]\ndir = \"relative\"\n",
		"empty command arg": "[launchers.prism]\ncommand = [\"a\", \"\"]\n",
		"command not list":  "[launchers.prism]\ncommand = \"prismlauncher\"\n",
		"unknown field":     "[launchers.prism]\nextra = 1\n",
		"dir not string":    "[launchers.prism]\ndir = 1\n",
	}
	for name, body := range refused {
		t.Run(name, func(t *testing.T) {
			_, err := Load(write1(t, "format = 1\n"+body), noEnv)
			if model.CodeOf(err) != model.CodeUsage {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestLauncherKeysAndSet(t *testing.T) {
	dir := t.TempDir()
	keys := Keys()
	for _, name := range model.LauncherNames() {
		for _, field := range []string{"command", "dir"} {
			key := "launchers." + string(name) + "." + field
			if !contains(keys, key) {
				t.Errorf("Keys lacks %s", key)
			}
			canonical, secret, err := Lookup(key)
			if err != nil || canonical != key || secret {
				t.Errorf("Lookup(%s) = %q %v %v", key, canonical, secret, err)
			}
		}
	}
	for _, key := range []string{"launchers.other.command", "launchers.prism.extra", "launchers.prism"} {
		if _, _, err := Lookup(key); model.CodeOf(err) != model.CodeUsage {
			t.Errorf("Lookup(%s) = %v", key, err)
		}
	}

	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("# settings\nformat = 1\n[launchers.prism]\ndir = '"+rooted("/old")+"' # old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"flatpak", "run", "org.prismlauncher.PrismLauncher"}
	value := strings.Join(args, string(os.PathListSeparator))
	for _, step := range []struct{ key, value, want string }{
		{"launchers.prism.dir", dir, dir},
		{"launchers.prism.command", value, value},
	} {
		if err := Set(path, step.key, step.value); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load(path, noEnv)
		if err != nil || cfg.Value(step.key) != step.want {
			t.Fatalf("%s: %q %v", step.key, cfg.Value(step.key), err)
		}
	}
	data, err := os.ReadFile(path) // #nosec G304 -- a test file
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "# settings") || !strings.Contains(text, "# old") || !strings.Contains(text, "command = [") {
		t.Fatalf("comments or list lost:\n%s", text)
	}

	// Removing one field keeps the other; removing both removes the table.
	if err := Set(path, "launchers.prism.command", ""); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path, noEnv)
	if err != nil || cfg.Launchers["prism"].Dir != dir || len(cfg.Launchers["prism"].Command) != 0 {
		t.Fatalf("after removing command: %+v %v", cfg.Launchers, err)
	}
	if err := Set(path, "launchers.prism.dir", ""); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(path, noEnv)
	if err != nil || len(cfg.Launchers) != 0 {
		t.Fatalf("after removing dir: %+v %v", cfg.Launchers, err)
	}

	// A new table is appended.
	if err := Set(path, "launchers.cmd-launcher.dir", dir); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(path, noEnv)
	if err != nil || cfg.Launchers["cmd-launcher"].Dir != dir {
		t.Fatalf("cmd-launcher: %+v %v", cfg.Launchers, err)
	}

	for _, step := range []struct{ key, value string }{
		{"launchers.prism.dir", "relative"},
		{"launchers.prism.command", "a" + string(os.PathListSeparator)},
		{"launchers.prism.command", "a" + string(os.PathListSeparator) + "b" + string(os.PathListSeparator)},
	} {
		if err := Set(path, step.key, step.value); model.CodeOf(err) != model.CodeUsage {
			t.Errorf("Set(%s, %q) = %v", step.key, step.value, err)
		}
	}

	// An inline table that cannot be edited by line is rewritten.
	inline := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(inline, []byte("format = 1\nlaunchers = { prism = { dir = '"+rooted("/old")+"' } }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Set(inline, "launchers.prism.dir", dir); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(inline, noEnv)
	if err != nil || cfg.Launchers["prism"].Dir != dir {
		t.Fatalf("inline table: %+v %v", cfg.Launchers, err)
	}
}

func contains(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}
