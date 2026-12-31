package launcher

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func TestFillMemory(t *testing.T) {
	for _, c := range []struct{ memory, minMemory, wantMemory, wantMin int }{
		{10240, 0, 10240, 512},
		{256, 0, 256, 256},
		{0, 1024, 4096, 1024},
		{0, 8192, 8192, 8192},
		{2048, 1024, 2048, 1024},
		{0, 0, 4096, 512},
	} {
		got := FillMemory(model.JavaSettings{Memory: c.memory, MinMemory: c.minMemory})
		if got.Memory != c.wantMemory || got.MinMemory != c.wantMin {
			t.Errorf("%+v: %+v", c, got)
		}
		defaults := MemoryDefaults(got)
		if c.memory == 0 && !defaults.Memory || c.minMemory == 0 && !defaults.MinMemory {
			t.Errorf("%+v: a filled size is not a default: %+v", c, defaults)
		}
	}
	if MemoryDefaults(model.JavaSettings{}) != (JavaDefaults{}) {
		t.Error("unset sizes are defaults")
	}
}

func TestSettingsFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.cfg")
	if _, _, err := ReadSettings(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("old"), 0o640); err != nil { // #nosec G306 -- the mode is under test
		t.Fatal(err)
	}
	_, mode, err := ReadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := ReplaceSettings(path, []byte("new"), mode); err != nil {
		t.Fatal(err)
	}
	data, after, err := ReadSettings(path)
	if err != nil || string(data) != "new" || after != mode {
		t.Fatalf("%q %v %v", data, after, err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(path, link); err != nil {
		t.Skip(err)
	}
	for _, bad := range []string{link, dir} {
		if _, _, err := ReadSettings(bad); model.CodeOf(err) != model.CodeUnsafePath {
			t.Errorf("%s: %v", bad, err)
		}
	}
	if err := ReplaceSettings(filepath.Join(dir, "gone", "x"), nil, 0o600); model.CodeOf(err) != model.CodeInternal {
		t.Error(err)
	}
	if err := ReplaceSettings(dir, nil, 0o600); err == nil {
		t.Error("replaced a folder")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 2 {
		t.Errorf("left something behind: %v %v", entries, err)
	}
}
