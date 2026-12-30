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
