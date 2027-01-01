package kit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestIconsAreUsedAndDrawn(t *testing.T) {
	code, err := os.ReadFile("icons.go")
	if err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob("icons/*.svg")
	if err != nil || len(files) == 0 {
		t.Fatalf("icons = %v, %v", files, err)
	}
	for _, file := range files {
		if !strings.Contains(string(code), "//go:embed "+filepath.ToSlash(file)+"\n") {
			t.Errorf("%s is not used", file)
		}
		data, err := os.ReadFile(file) //nolint:gosec // a file of this package
		if err != nil {
			t.Fatal(err)
		}
		icon, err := ui.ParseSVG(data)
		if err != nil {
			t.Errorf("%s: %v", file, err)
			continue
		}
		if missing := icon.Unsupported(); len(missing) > 0 {
			t.Errorf("%s has what MyGo does not draw: %q", file, missing)
		}
	}
}
