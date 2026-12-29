package cli_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func TestJSONUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		{"ls", "--bogus", "--json=true"}, {"ls", "--bogus", "--json"}, {"--json"}, {"config", "--json"}, {"nope", "--json"},
	} {
		p := newEditPack(t)
		code, stdout, _ := p.run(args...)
		var got result
		if err := json.Unmarshal([]byte(stdout), &got); err != nil || got.Error == nil {
			t.Errorf("%v: stdout is not one failure object: %q", args, stdout)
			continue
		}
		if code != 2 || got.OK || got.Error.Code != model.CodeUsage {
			t.Errorf("%v: exit %d, %+v", args, code, got)
		}
	}
}

func TestExportRefusesLinkedDist(t *testing.T) {
	p := newEditPack(t)
	victim := t.TempDir()
	if err := os.Symlink(victim, filepath.Join(p.dir, "dist")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if code, _, stderr := p.run("export", "modrinth"); code != 6 {
		t.Errorf("exit %d: %s", code, stderr)
	}
	left, err := os.ReadDir(victim)
	if err != nil || len(left) != 0 {
		t.Errorf("written through the link: %v %v", left, err)
	}
}
