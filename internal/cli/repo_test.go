package cli_test

import (
	"strings"
	"testing"
)

// TestRepoWithoutGitInstalled: the output does not speak of a repository that
// is not there.
func TestRepoWithoutGitInstalled(t *testing.T) {
	p := newEditPack(t)
	t.Setenv("PATH", t.TempDir())
	code, stdout, stderr := p.run("repo", "../ws", "--pin", "v1.2.3")
	if code != 0 || !strings.Contains(stderr, "Git is not installed") {
		t.Fatalf("exit %d: %s%s", code, stdout, stderr)
	}
	if strings.Contains(stdout, "Git repository") {
		t.Errorf("a repository is reported: %s", stdout)
	}
}

// TestRepoFoldsTheSkill: the text has one line for each skill folder.
func TestRepoFoldsTheSkill(t *testing.T) {
	p := newEditPack(t)
	args := []string{"repo", "../ws", "--pin", "v1.2.3", "--no-git"}
	for _, verb := range []string{"create", "keep  "} {
		code, stdout, stderr := p.run(args...)
		if code != 0 {
			t.Fatalf("exit %d: %s%s", code, stdout, stderr)
		}
		if !strings.Contains(stdout, "  "+verb+" .claude/skills/packdex/ (files: ") || strings.Contains(stdout, "SKILL.md") {
			t.Errorf("want one line for the skill: %s", stdout)
		}
	}
}
