// Package userconfig reads and edits the user's config.toml (SPEC section 7).
package userconfig

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/pelletier/go-toml/v2"

	"github.com/rigerc/packdex/internal/model"
)

// Default and maximum number of parallel downloads.
const (
	DefaultConcurrency = 8
	MaxConcurrency     = 32
)

// Credentials are secrets. They must never be printed.
type Credentials struct {
	CurseForgeAPIKey string `toml:"curseforge_api_key,omitempty"`
	ModrinthToken    string `toml:"modrinth_token,omitempty"`
	ModDexToken      string `toml:"moddex_token,omitempty"`
	GitHubToken      string `toml:"github_token,omitempty"`
}

// LauncherConfig is the [launchers.<name>] table: how to start a launcher
// program and where its data folder is.
type LauncherConfig struct {
	// Command is the program and leading arguments. Empty finds the default on
	// PATH.
	Command []string `toml:"command,omitempty"`
	// Dir is the launcher's data folder. Empty uses the platform default.
	Dir string `toml:"dir,omitempty"`
}

// Config is the content of config.toml.
type Config struct {
	Format      int    `toml:"format"`
	Catalog     string `toml:"catalog,omitempty"`
	CacheDir    string `toml:"cache_dir,omitempty"`
	Concurrency int    `toml:"concurrency,omitempty"`
	// Credentials come from the environment and the keyring, never the file.
	Credentials Credentials `toml:"-"`
	// Keyring lists the keys of the Credentials that came from the keyring.
	Keyring []string `toml:"-"`
	// InFile holds credentials found in the file, where older versions kept them.
	// They are not used, only reported and removed.
	InFile Credentials `toml:"credentials,omitempty"`
	// JavaPaths are Java programs that `run server` tries first.
	JavaPaths []string `toml:"java_paths,omitempty"`
	// AcceptEULA accepts Minecraft's EULA for `run server`. Only the user's own
	// config can; a pack cannot.
	AcceptEULA bool `toml:"accept_eula,omitempty"`
	// PlayerName is the name `play` gives a player without an account.
	PlayerName string `toml:"player_name,omitempty"`
	// Launchers holds per-launcher settings keyed by launcher name.
	Launchers map[string]LauncherConfig `toml:"launchers,omitempty"`
}

// Path returns config.toml inside the user's config folder.
func Path() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", &model.Error{Code: model.CodeInternal, Message: "cannot find the user config folder", Hint: "", Entries: nil, Err: err}
	}
	return filepath.Join(dir, "packdex", "config.toml"), nil
}

// Load reads path; a missing file gives the defaults. Credentials come from
// environment variables only; those of the keyring are added by the caller.
func Load(path string, getenv func(string) string) (Config, error) {
	cfg, err := read(path)
	if err != nil {
		return cfg, err
	}
	override := func(name string, dst *string) {
		if v := strings.TrimSpace(getenv(name)); v != "" {
			*dst = v
		}
	}
	override("CURSEFORGE_API_KEY", &cfg.Credentials.CurseForgeAPIKey)
	override("MODRINTH_TOKEN", &cfg.Credentials.ModrinthToken)
	override("MODDEX_TOKEN", &cfg.Credentials.ModDexToken)
	override("GITHUB_TOKEN", &cfg.Credentials.GitHubToken)
	if cfg.Catalog == "" {
		cfg.Catalog = "auto"
	}
	if cfg.Concurrency == 0 {
		cfg.Concurrency = DefaultConcurrency
	}
	return cfg, nil
}

// written tells a setting left out of the file from one set to its zero value.
type written struct {
	Format      int     `toml:"format"`
	Concurrency *int    `toml:"concurrency"`
	CacheDir    *string `toml:"cache_dir"`
	PlayerName  *string `toml:"player_name"`
}

func read(path string) (Config, error) {
	var cfg Config
	noCredentials := Credentials{CurseForgeAPIKey: "", ModrinthToken: "", ModDexToken: "", GitHubToken: ""}
	data, err := os.ReadFile(path) // #nosec G304 -- the user's own config file
	if errors.Is(err, fs.ErrNotExist) {
		return Config{Format: 1, Catalog: "", CacheDir: "", Concurrency: 0,
			Credentials: noCredentials, Keyring: nil, InFile: noCredentials, JavaPaths: nil, AcceptEULA: false, PlayerName: ""}, nil
	}
	if err != nil {
		return cfg, invalid("cannot read config.toml", err)
	}
	// A newer format is reported as such, whatever fields it adds.
	var head written
	if err := toml.Unmarshal(data, &head); err != nil {
		return cfg, invalid("config.toml is not valid", nil)
	}
	if head.Format > 1 {
		return cfg, &model.Error{Code: model.CodeFormatTooNew, Message: "config.toml was written by a newer packdex", Hint: "Upgrade packdex", Entries: nil, Err: nil}
	}
	dec := toml.NewDecoder(bytes.NewReader(data)).DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		// go-toml errors can quote the source line, which may hold a key.
		return cfg, invalid("config.toml is not valid", nil)
	}
	return cfg, cfg.check(head)
}

func (c Config) check(in written) error {
	switch {
	case c.Format != 1:
		return invalid("config.toml: format = 1 is required", nil)
	case c.Catalog != "" && c.Catalog != "auto" && c.Catalog != "moddex" && c.Catalog != "direct":
		return invalid("config.toml: catalog must be auto, moddex or direct", nil)
	case in.Concurrency != nil && (*in.Concurrency < 1 || *in.Concurrency > MaxConcurrency):
		return invalid("config.toml: concurrency must be 1 to 32", nil)
	case in.CacheDir != nil && !filepath.IsAbs(*in.CacheDir):
		return invalid("config.toml: cache_dir must be an absolute path", nil)
	case slices.ContainsFunc(c.JavaPaths, relative):
		return invalid("config.toml: java_paths must be absolute paths", nil)
	case in.PlayerName != nil && model.CheckPlayerName(*in.PlayerName) != nil:
		return invalid("config.toml: player_name must be 3 to 16 characters of A-Z, a-z, 0-9 and _", nil)
	}
	for name, lc := range c.Launchers {
		if !IsLauncherName(name) {
			return invalid("config.toml: launchers."+name+" is not a launcher name", nil)
		}
		if lc.Dir != "" && !filepath.IsAbs(lc.Dir) {
			return invalid("config.toml: launchers."+name+".dir must be an absolute path", nil)
		}
		if err := CheckCommand(lc.Command); err != nil {
			return invalid("config.toml: launchers."+name+".command "+err.Error(), nil)
		}
	}
	return nil
}

// IsLauncherName reports whether name is a launcher packdex knows.
func IsLauncherName(name string) bool {
	return slices.Contains(model.LauncherNames(), model.LauncherName(name))
}

// CheckCommand checks a launcher command list from config.toml.
func CheckCommand(command []string) error {
	for _, arg := range command {
		switch {
		case arg == "":
			return errors.New("has an empty argument")
		case strings.ContainsFunc(arg, unicode.IsControl):
			return errors.New("has an invalid argument")
		}
	}
	return nil
}

func relative(path string) bool { return !filepath.IsAbs(path) }

func invalid(msg string, err error) error {
	return &model.Error{Code: model.CodeUsage, Message: msg, Hint: "Fix the file; packdex config path shows where it is", Entries: nil, Err: err}
}
