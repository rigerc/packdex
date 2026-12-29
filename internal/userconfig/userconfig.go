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
	ModDexToken      string `toml:"moddex_token,omitempty"`
	GitHubToken      string `toml:"github_token,omitempty"`
}

// Config is the content of config.toml.
type Config struct {
	Format      int         `toml:"format"`
	Catalog     string      `toml:"catalog,omitempty"`
	CacheDir    string      `toml:"cache_dir,omitempty"`
	Concurrency int         `toml:"concurrency,omitempty"`
	Credentials Credentials `toml:"credentials,omitempty"`
	// JavaPaths are Java programs that `run server` tries first.
	JavaPaths []string `toml:"java_paths,omitempty"`
	// AcceptEULA accepts Minecraft's EULA for `run server`. Only the user's own
	// config can; a pack cannot.
	AcceptEULA bool `toml:"accept_eula,omitempty"`
}

// Path returns config.toml inside the user's config folder.
func Path() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", &model.Error{Code: model.CodeInternal, Message: "cannot find the user config folder", Hint: "", Entries: nil, Err: err}
	}
	return filepath.Join(dir, "packdex", "config.toml"), nil
}

// Load reads path; a missing file gives the defaults. Environment variables win
// over the file.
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
}

func read(path string) (Config, error) {
	var cfg Config
	data, err := os.ReadFile(path) // #nosec G304 -- the user's own config file
	if errors.Is(err, fs.ErrNotExist) {
		return Config{Format: 1, Catalog: "", CacheDir: "", Concurrency: 0, Credentials: Credentials{
			CurseForgeAPIKey: "", ModDexToken: "", GitHubToken: "",
		}, JavaPaths: nil, AcceptEULA: false}, nil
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
	}
	return nil
}

func relative(path string) bool { return !filepath.IsAbs(path) }

func invalid(msg string, err error) error {
	return &model.Error{Code: model.CodeUsage, Message: msg, Hint: "Fix the file; packdex config path shows where it is", Entries: nil, Err: err}
}
