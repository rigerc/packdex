package userconfig

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func TestSetKeepsComments(t *testing.T) {
	tests := []struct {
		name, before, key, value, want string
	}{
		{"new file", "", "concurrency", "4", "format = 1\nconcurrency = 4\n"},
		{
			"replace keeps the comment",
			"# mine\nformat = 1\ncatalog = \"auto\" # why # not\n", "catalog", "direct",
			"# mine\nformat = 1\ncatalog = 'direct' # why # not\n",
		},
		{
			"hash inside a string", "format = 1\n[credentials]\ngithub_token = 'a#b' # old\n", "github_token", "c",
			"format = 1\n[credentials]\ngithub_token = 'c' # old\n",
		},
		{
			"insert before the table", "format = 1\n\n[credentials]\ngithub_token = 'x'\n", "catalog", "moddex",
			"format = 1\ncatalog = 'moddex'\n\n[credentials]\ngithub_token = 'x'\n",
		},
		{
			"new table", "format = 1", "moddex_token", "t",
			"format = 1\n\n[credentials]\nmoddex_token = 't'\n",
		},
		{
			"remove", "format = 1\nconcurrency = 4\n# end\n", "concurrency", "",
			"format = 1\n# end\n",
		},
		{"remove what is not there", "format = 1\n", "catalog", "", "format = 1\n"},
		{
			// Not editable by line, so the file is rewritten.
			"inline table", "format = 1\ncredentials = { github_token = 'x' }\n", "github_token", "y",
			"format = 1\n\n[credentials]\ngithub_token = 'y'\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "sub", "config.toml")
			if tt.before != "" {
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(tt.before), 0o644); err != nil { //nolint:gosec // a loose mode on purpose
					t.Fatal(err)
				}
			}
			if err := Set(path, tt.key, tt.value); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(path) //nolint:gosec // test file
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("got:\n%q\nwant:\n%q", got, tt.want)
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
				t.Errorf("mode %v", info.Mode())
			}
		})
	}
}

func TestSetFailures(t *testing.T) {
	const secret = "s3cret"
	path := filepath.Join(t.TempDir(), "config.toml")
	for _, tt := range []struct{ key, value string }{
		{"nope", secret},
		{secret, "x"},
		{"catalog", secret},
		{"concurrency", secret},
		{"concurrency", "0"},
		{"cache_dir", "relative"},
		{"github_token", secret + "\nmore"},
	} {
		err := Set(path, tt.key, tt.value)
		if model.CodeOf(err) != model.CodeUsage || strings.Contains(err.Error(), secret) {
			t.Errorf("Set(%q, %q) = %v", tt.key, tt.value, err)
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("a refused value created the file")
	}
	if err := os.WriteFile(path, []byte("format = 2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Set(path, "concurrency", "2"); model.CodeOf(err) != model.CodeFormatTooNew {
		t.Errorf("newer format: %v", err)
	}
}

func TestSetFollowsALink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real.toml")
	link := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(target, []byte("format = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skip("no symlinks:", err)
	}
	if err := Set(link, "concurrency", "2"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(link)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("link replaced: %v %v", info, err)
	}
}
