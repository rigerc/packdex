package library

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Version is the library.json schema version.
const Version = 1

const fileName = "library.json"

// File is the persisted desktop library state. It holds only what the user chose:
// the roots, and how the packs are shown; pack data is read from disk (D5).
type File struct {
	Version int      `json:"version"`
	Roots   []string `json:"roots,omitempty"`
	// Table shows the packs as a table, and not as cards.
	Table bool `json:"table,omitempty"`
}

// FilePath returns the library.json path inside the app data dir.
func FilePath(dataDir string) string {
	return filepath.Join(dataDir, fileName)
}

// Load reads library.json. A missing file returns an empty library.
func Load(path string) (File, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- app-owned data file
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return File{Version: Version}, nil
		}
		return File{}, fmt.Errorf("read %s: %w", path, err)
	}
	var f File
	if err := json.Unmarshal(data, &f); err != nil {
		return File{}, fmt.Errorf("read %s: %w", path, err)
	}
	if f.Version == 0 {
		f.Version = Version
	}
	if f.Version > Version {
		return File{}, fmt.Errorf("read %s: version %d is newer than supported %d", path, f.Version, Version)
	}
	if f.Roots == nil {
		f.Roots = []string{}
	}
	return f, nil
}

// Save writes library.json atomically.
func Save(path string, f File) error {
	if f.Version == 0 {
		f.Version = Version
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return fmt.Errorf("save %s: %w", path, err)
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return fmt.Errorf("save %s: %w", path, err)
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil { // #nosec G304 -- app-owned data file
		return fmt.Errorf("save %s: %w", path, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("save %s: %w", path, err)
	}
	return nil
}
