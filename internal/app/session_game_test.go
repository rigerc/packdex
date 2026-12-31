package app

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestSharedGameDir(t *testing.T) {
	home, data := t.TempDir(), t.TempDir()
	found := func() (string, error) { return home, nil }
	for _, c := range []struct {
		goos, variable, value, want string
	}{
		{"linux", "XDG_DATA_HOME", data, filepath.Join(data, "packdex", "game")},
		{"linux", "XDG_DATA_HOME", "relative", filepath.Join(home, ".local", "share", "packdex", "game")},
		{"linux", "", "", filepath.Join(home, ".local", "share", "packdex", "game")},
		{"darwin", "XDG_DATA_HOME", data, filepath.Join(home, "Library", "Application Support", "packdex", "game")},
		{"windows", "LocalAppData", data, filepath.Join(data, "packdex", "game")},
		{"windows", "", "", filepath.Join(home, "AppData", "Local", "packdex", "game")},
	} {
		getenv := func(name string) string {
			if name == c.variable {
				return c.value
			}
			return ""
		}
		if got := sharedGameDir(c.goos, getenv, found); got != c.want {
			t.Errorf("%s with %s=%q: %q, want %q", c.goos, c.variable, c.value, got, c.want)
		}
	}
	none := func() (string, error) { return "", errors.New("no home") }
	if got := sharedGameDir("linux", func(string) string { return "" }, none); got != "" {
		t.Errorf("without a home: %q", got)
	}
}
