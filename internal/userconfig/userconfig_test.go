package userconfig

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func noEnv(string) string { return "" }

// rooted makes a path that is absolute on this system from one with a leading
// slash, which alone is relative on Windows.
func rooted(path string) string {
	if runtime.GOOS == "windows" {
		return "C:" + path
	}
	return path
}

func write1(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadMissingFile(t *testing.T) {
	cfg, err := Load(filepath.Join(t.TempDir(), "config.toml"), noEnv)
	if err != nil || cfg.Format != 1 || cfg.Catalog != "auto" || cfg.Concurrency != DefaultConcurrency || cfg.CacheDir != "" {
		t.Fatalf("got %+v %v", cfg, err)
	}
}

func TestLoadFileAndEnvironment(t *testing.T) {
	cache := t.TempDir()
	path := write1(t, "format = 1\ncatalog = \"direct\"\ncache_dir = '"+cache+"'\nconcurrency = 32\n"+
		"[credentials]\ncurseforge_api_key = \"file-cf\"\nmodrinth_token = \"file-mr\"\nmoddex_token = \"file-md\"\ngithub_token = \"file-gh\"\n")
	env := map[string]string{"CURSEFORGE_API_KEY": "env-cf", "MODRINTH_TOKEN": "env-mr", "MODDEX_TOKEN": "  ", "GITHUB_TOKEN": "env-gh"}
	cfg, err := Load(path, func(name string) string { return env[name] })
	want := Config{
		Format: 1, Catalog: "direct", CacheDir: cache, Concurrency: 32,
		Credentials: Credentials{CurseForgeAPIKey: "env-cf", ModrinthToken: "env-mr", ModDexToken: "", GitHubToken: "env-gh"},
		InFile:      Credentials{CurseForgeAPIKey: "file-cf", ModrinthToken: "file-mr", ModDexToken: "file-md", GitHubToken: "file-gh"},
		JavaPaths:   nil, AcceptEULA: false,
	}
	if err != nil || !reflect.DeepEqual(cfg, want) {
		t.Fatalf("got %+v %v", cfg, err)
	}
}

func TestLoadRefuses(t *testing.T) {
	const secret = "s3cret"
	credential := "\n[credentials]\ngithub_token = \"" + secret + "\"\n"
	tests := map[string]struct {
		content, text string
		code          model.Code
	}{
		"no format":            {"concurrency = 4\n", "format = 1", model.CodeUsage},
		"empty file":           {"", "format = 1", model.CodeUsage},
		"format 0":             {"format = 0\n", "format = 1", model.CodeUsage},
		"newer format":         {"format = 2\nnew_field = 1\n", "newer", model.CodeFormatTooNew},
		"concurrency 0":        {"format = 1\nconcurrency = 0\n", "1 to 32", model.CodeUsage},
		"concurrency 33":       {"format = 1\nconcurrency = 33\n", "1 to 32", model.CodeUsage},
		"negative concurrency": {"format = 1\nconcurrency = -1\n", "1 to 32", model.CodeUsage},
		"relative cache":       {"format = 1\ncache_dir = \"cache\"\n", "absolute", model.CodeUsage},
		"home cache":           {"format = 1\ncache_dir = \"~/cache\"\n", "absolute", model.CodeUsage},
		"relative java":        {"format = 1\njava_paths = [\"java\"]\n", "absolute", model.CodeUsage},
		"java not a list":      {"format = 1\njava_paths = \"/j\"\n", "not valid", model.CodeUsage},
		"empty cache":          {"format = 1\ncache_dir = \"\"\n", "absolute", model.CodeUsage},
		"catalog":              {"format = 1\ncatalog = \"x\"\n", "catalog", model.CodeUsage},
		"unknown field":        {"format = 1\nextra = 1" + credential, "not valid", model.CodeUsage},
		"broken TOML":          {"format = 1" + credential + "x = \n", "not valid", model.CodeUsage},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := Load(write1(t, tt.content), noEnv)
			if model.CodeOf(err) != tt.code || !strings.Contains(err.Error(), tt.text) || strings.Contains(err.Error(), secret) {
				t.Errorf("got %v", err)
			}
		})
	}
	if _, err := Load(t.TempDir(), noEnv); model.CodeOf(err) != model.CodeUsage {
		t.Errorf("a folder: %v", err)
	}
}

func TestPath(t *testing.T) {
	path, err := Path()
	if err != nil {
		t.Skip("no config folder:", err)
	}
	if !strings.HasSuffix(filepath.ToSlash(path), "packdex/config.toml") {
		t.Errorf("got %s", path)
	}
}

func TestLookupAndValue(t *testing.T) {
	cache := t.TempDir()
	path := filepath.Join(t.TempDir(), "config.toml")
	values := map[string]string{
		"catalog": "moddex", "cache_dir": cache, "concurrency": strconv.Itoa(MaxConcurrency),
		"java_paths": cache + string(os.PathListSeparator) + t.TempDir(), "accept_eula": "true",
	}
	for _, key := range Keys() {
		canonical, secret, err := Lookup(strings.TrimPrefix(key, "credentials."))
		if err != nil || canonical != key || secret != strings.HasPrefix(key, "credentials.") {
			t.Errorf("Lookup(%s) = %s %v %v", key, canonical, secret, err)
		}
		if secret {
			if err := Set(path, key, "s3cret"); model.CodeOf(err) != model.CodeUsage || strings.Contains(err.Error(), "s3cret") {
				t.Errorf("a credential was written to the file: %v", err)
			}
			continue
		}
		if err := Set(path, key, values[key]); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := Load(path, noEnv)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range Keys() {
		if got := cfg.Value(key); got != values[key] {
			t.Errorf("Value(%s) = %q", key, got)
		}
	}
	var empty Config
	if empty.Value("concurrency") != "" || empty.Value("nope") != "" {
		t.Error("unset values must be empty")
	}
}

func TestAddFromKeyring(t *testing.T) {
	var cfg Config
	for _, key := range CredentialKeys() {
		cfg.AddFromKeyring(key, "")
		if cfg.Value(key) != "" || len(cfg.Keyring) != 0 {
			t.Fatalf("an empty %s was added", key)
		}
	}
	cfg.AddFromKeyring("catalog", "x")
	for _, key := range CredentialKeys() {
		cfg.AddFromKeyring(key, key+"!")
	}
	for _, key := range CredentialKeys() {
		if cfg.Value(key) != key+"!" {
			t.Errorf("Value(%s) = %q", key, cfg.Value(key))
		}
	}
	if !reflect.DeepEqual(cfg.Keyring, CredentialKeys()) || len(cfg.Keyring) != 4 || len(cfg.KeysInFile()) != 0 {
		t.Errorf("got %+v", cfg)
	}
}

func TestSetNewSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	java := t.TempDir()
	before := "# mine\nformat = 1\njava_paths = [\n  '" + rooted("/old") + "', # gone\n]\n"
	if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct{ key, value, want string }{
		{"java_paths", java, java},
		{"accept_eula", "true", "true"},
		{"accept_eula", "false", "false"},
		{"accept_eula", "", "false"},
		{"java_paths", "", ""},
	} {
		if err := Set(path, step.key, step.value); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load(path, noEnv)
		if err != nil || cfg.Value(step.key) != step.want {
			t.Fatalf("%s=%q: %q %v", step.key, step.value, cfg.Value(step.key), err)
		}
	}
	for key, value := range map[string]string{"java_paths": "relative", "accept_eula": "yes"} {
		if err := Set(path, key, value); model.CodeOf(err) != model.CodeUsage {
			t.Errorf("%s=%q: %v", key, value, err)
		}
	}
}
