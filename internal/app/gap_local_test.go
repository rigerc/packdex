package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func TestTrackedLocalStopsInstallAndCapture(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir, chosen := t.TempDir(), t.TempDir()
	gapOpen(t, dir, header)
	if err := os.MkdirAll(filepath.Join(dir, ".packdex"), 0o750); err != nil {
		t.Fatal(err)
	}
	local := "format = 1\nclient = '" + chosen + "'\n"
	if err := os.WriteFile(filepath.Join(dir, ".packdex", "local.toml"), []byte(local), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "--quiet"}, {"add", "-f", ".packdex/local.toml"}} {
		cmd := exec.CommandContext(context.Background(), "git", append([]string{"-C", dir}, args...)...) //nolint:gosec // test arguments
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	var d Deps
	var q InstallRequest
	q.WorkDir = dir
	if _, _, err := d.Install(context.Background(), q); model.CodeOf(err) != model.CodeUnsafePath {
		t.Errorf("install: %v", err)
	}
	if _, err := d.Capture(CaptureRequest{WorkDir: dir, Side: "", Paths: nil}); model.CodeOf(err) != model.CodeUnsafePath {
		t.Errorf("capture: %v", err)
	}
	if entries, err := os.ReadDir(chosen); err != nil || len(entries) != 0 {
		t.Errorf("the chosen folder was written to: %v %v", entries, err)
	}
}
