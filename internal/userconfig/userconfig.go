// Package userconfig reads and edits the user's config.toml (SPEC section 7).
package userconfig

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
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

func read(path string) (Config, error) {
	cfg := Config{Format: 1}
	data, err := os.ReadFile(path) // #nosec G304 -- the user's own config file
	if errors.Is(err, fs.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, invalid("cannot read config.toml", err)
	}
	dec := toml.NewDecoder(bytes.NewReader(data)).DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		// go-toml errors can quote the source line, which may hold a key.
		return cfg, invalid("config.toml is not valid", nil)
	}
	return cfg, cfg.check()
}

func (c Config) check() error {
	switch {
	case c.Format > 1:
		return &model.Error{Code: model.CodeFormatTooNew, Message: "config.toml was written by a newer packdex", Hint: "Upgrade packdex", Entries: nil, Err: nil}
	case c.Format != 1:
		return invalid("config.toml: format must be 1", nil)
	case c.Catalog != "" && c.Catalog != "auto" && c.Catalog != "moddex" && c.Catalog != "direct":
		return invalid("config.toml: catalog must be auto, moddex or direct", nil)
	case c.Concurrency < 0 || c.Concurrency > MaxConcurrency:
		return invalid("config.toml: concurrency must be 1 to 32", nil)
	}
	return nil
}

func invalid(msg string, err error) error {
	return &model.Error{Code: model.CodeUsage, Message: msg, Hint: "Fix the file, or change it with packdex config set", Entries: nil, Err: err}
}
