package workspace_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/workspace"
	"github.com/rigerc/packdex/skills"
)

func planSkills(t *testing.T, dir string, update bool) (*workspace.Plan, []string) {
	t.Helper()
	p := &workspace.Plan{Dir: dir}
	linked, err := p.AddSkills(update)
	if err != nil {
		t.Fatalf("AddSkills: %v", err)
	}
	return p, linked
}

func writeFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSkillsAreWholeCopies(t *testing.T) {
	dir := t.TempDir()
	p, _ := planSkills(t, dir, false)
	if err := p.Apply(); err != nil {
		t.Fatal(err)
	}
	for _, to := range workspace.SkillDirs() {
		err := fs.WalkDir(skills.Packdex, "packdex", func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			want, err := skills.Packdex.ReadFile(path)
			if err != nil {
				return err
			}
			got := read(t, filepath.Join(dir, filepath.FromSlash(to), filepath.FromSlash(strings.TrimPrefix(path, "packdex/"))))
			if got != string(want) {
				t.Errorf("%s in %s differs from the skill", path, to)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, update := range []bool{false, true} {
		p, _ := planSkills(t, dir, update)
		for _, item := range p.Items {
			if item.Decision != workspace.Skip {
				t.Errorf("update %v: %s is %v on a second run, want skip", update, item.Path, item.Decision)
			}
		}
	}
}

func TestSkillsKeepOrUpdateAnExistingFolder(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, ".claude", "skills", "packdex")
	writeFile(t, filepath.Join(folder, "SKILL.md"), "mine")
	writeFile(t, filepath.Join(folder, "extra.md"), "extra")

	p, _ := planSkills(t, dir, false)
	if err := p.Apply(); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(folder, "SKILL.md")); got != "mine" {
		t.Errorf("the skill was changed without update: %s", got)
	}
	if _, err := os.Lstat(filepath.Join(folder, "references")); !os.IsNotExist(err) {
		t.Errorf("files were added to a folder that was there: %v", err)
	}

	p, _ = planSkills(t, dir, true)
	if got := decision(t, p, ".claude/skills/packdex/SKILL.md"); got != workspace.Update {
		t.Errorf("SKILL.md with update: %v, want update", got)
	}
	if got := decision(t, p, ".claude/skills/packdex/references/packdex.md"); got != workspace.Create {
		t.Errorf("a missing page with update: %v, want create", got)
	}
	if err := p.Apply(); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(folder, "SKILL.md")); !strings.Contains(got, "name: packdex") {
		t.Errorf("the skill was not updated: %s", got)
	}
	if got := read(t, filepath.Join(folder, "extra.md")); got != "extra" {
		t.Errorf("another file was changed: %s", got)
	}
}

func TestSkillsLeaveOutALinkedFolder(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".claude"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, ".claude", "skills")); err != nil {
		t.Fatal(err)
	}
	p, linked := planSkills(t, dir, true)
	if !slices.Equal(linked, []string{".claude/skills/packdex"}) {
		t.Errorf("linked: %v", linked)
	}
	for _, item := range p.Items {
		if !strings.HasPrefix(item.Path, ".agents/") {
			t.Errorf("%s would be written through a link", item.Path)
		}
	}
	if len(p.Items) == 0 {
		t.Error("the other copy is missing")
	}
}

func TestSkillsRefuseALinkedFileOnUpdate(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, ".agents", "skills", "packdex")
	if err := os.MkdirAll(folder, 0o750); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "mine.md")
	writeFile(t, target, "mine")
	if err := os.Symlink(target, filepath.Join(folder, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := (&workspace.Plan{Dir: dir}).AddSkills(true); model.CodeOf(err) != model.CodeUnsafePath {
		t.Errorf("update over a linked file: %v, want unsafe_path", err)
	}
	planSkills(t, dir, false) // kept as it is
}

func TestSkillsRefuseAFileAsFolder(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".agents"), "x")
	if _, err := (&workspace.Plan{Dir: dir}).AddSkills(false); err == nil {
		t.Error("a file in place of a folder was accepted")
	}
}
