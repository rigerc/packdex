package app_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"
)

func newRepoDeps(version string) *app.Deps {
	return &app.Deps{Version: version}
}

func runRepo(t *testing.T, version string, q app.RepoRequest) (app.RepoResult, []model.Warning, error) {
	t.Helper()
	return newRepoDeps(version).Repo(t.Context(), q)
}

func exists(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Lstat(path)
	if err == nil {
		return true
	}
	if os.IsNotExist(err) {
		return false
	}
	t.Fatalf("lstat %s: %v", path, err)
	return false
}

func TestRepoWritesAWorkspace(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ws")
	res, warnings, err := runRepo(t, "v1.2.3", app.RepoRequest{Dir: dir, Environ: os.Environ()})
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Errorf("warnings: %v", warnings)
	}
	if len(res.Created) == 0 || res.Pin != "v1.2.3" || !res.GitInitialized {
		t.Errorf("result: %+v", res)
	}
	if !exists(t, filepath.Join(dir, "README.md")) || !exists(t, filepath.Join(dir, "packs", ".gitkeep")) {
		t.Error("workspace files were not written")
	}
	if !exists(t, filepath.Join(dir, ".git")) {
		t.Error("git init did not run")
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		t.Skipf("git may be unavailable here: %v", err)
	}
}

func TestRepoWithoutGit(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ws")
	res, warnings, err := runRepo(t, "v1.2.3", app.RepoRequest{Dir: dir, NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.GitInitialized || len(warnings) != 0 {
		t.Errorf("result: %+v warnings: %v", res, warnings)
	}
	if exists(t, filepath.Join(dir, ".git")) {
		t.Error("git init ran with --no-git")
	}
	if !exists(t, filepath.Join(dir, "README.md")) {
		t.Error("the files were not written")
	}
}

func TestRepoSkipsGitInsideARepository(t *testing.T) {
	root := t.TempDir()
	if _, _, err := runRepo(t, "v1.2.3", app.RepoRequest{Dir: root, NoGit: true}); err != nil {
		t.Fatal(err)
	}
	res, warnings, err := runRepo(t, "v1.2.3", app.RepoRequest{Dir: filepath.Join(root, "inner"), NoGit: true, Environ: os.Environ()})
	if err != nil {
		t.Fatal(err)
	}
	if res.GitInitialized || len(warnings) != 0 {
		t.Errorf("a folder inside a repository was initialized: %+v %v", res, warnings)
	}
}

func TestRepoWithoutGitInstalled(t *testing.T) {
	if _, err := exec.LookPath("git"); err == nil {
		t.Skip("git is installed")
	}
	dir := filepath.Join(t.TempDir(), "ws")
	res, warnings, err := runRepo(t, "v1.2.3", app.RepoRequest{Dir: dir, Environ: os.Environ()})
	if err != nil {
		t.Fatal(err)
	}
	if res.GitInitialized || len(warnings) != 1 || warnings[0].Code != app.WarnRepoGit {
		t.Errorf("missing git is not a warning: %+v %v", res, warnings)
	}
}

func TestRepoDevVersionWarnsAboutThePin(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ws")
	res, warnings, err := runRepo(t, "dev", app.RepoRequest{Dir: dir, NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Pin != "" || len(warnings) != 1 || warnings[0].Code != app.WarnRepoPin {
		t.Errorf("a dev build without --pin: %+v %v", res, warnings)
	}
	if strings.Contains(readFile(t, filepath.Join(dir, ".github", "actions", "setup-packdex", "action.yml")), "packdex@dev") {
		t.Error("the dev version was filled in as a pin")
	}
}

func TestRepoRefusesInsideAPack(t *testing.T) {
	root := t.TempDir()
	pack := filepath.Join(root, "pack")
	if err := os.MkdirAll(pack, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pack, "packdex.toml"), []byte("format = 1\nname = \"T\"\nversion = \"1\"\nminecraft = \"1.21.1\"\n[loader]\nname = \"neoforge\"\nversion = \"21.1.200\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{pack, filepath.Join(pack, "sub")} {
		_, _, err := runRepo(t, "v1.2.3", app.RepoRequest{Dir: dir})
		if model.CodeOf(err) != model.CodeUsage {
			t.Errorf("repo in %s: %v, want usage", dir, err)
		}
	}
	// Next to the pack is fine.
	if _, _, err := runRepo(t, "v1.2.3", app.RepoRequest{Dir: filepath.Join(root, "workspace"), NoGit: true}); err != nil {
		t.Errorf("repo next to a pack: %v", err)
	}
}

func TestRepoPagesNeedsCI(t *testing.T) {
	_, _, err := runRepo(t, "v1.2.3", app.RepoRequest{Dir: t.TempDir(), Pages: true, NoCI: true})
	if model.CodeOf(err) != model.CodeUsage {
		t.Errorf("--pages with --no-ci: %v, want usage", err)
	}
}

func TestRepoPagesIsOptIn(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ws")
	site := filepath.Join(dir, ".github", "workflows", "site.yml")
	if _, _, err := runRepo(t, "v1.2.3", app.RepoRequest{Dir: dir, NoGit: true}); err != nil {
		t.Fatal(err)
	}
	if exists(t, site) {
		t.Fatal("the publishing workflow was written without --pages")
	}
	if _, _, err := runRepo(t, "v1.2.3", app.RepoRequest{Dir: dir, NoGit: true, Pages: true}); err != nil {
		t.Fatal(err)
	}
	if !exists(t, site) {
		t.Fatal("--pages did not add the workflow")
	}
}

func TestRepoMissing(t *testing.T) {
	dir := t.TempDir()
	for name, c := range map[string]struct {
		version string
		q       app.RepoRequest
		want    app.RepoMissing
	}{
		"dev build":    {"dev", app.RepoRequest{}, app.RepoMissing{Pin: true, Pages: true}},
		"release":      {"1.2.3", app.RepoRequest{}, app.RepoMissing{Pages: true}},
		"flags":        {"dev", app.RepoRequest{Pin: "v1.0.0", Pages: true}, app.RepoMissing{}},
		"no workflows": {"dev", app.RepoRequest{NoCI: true}, app.RepoMissing{}},
	} {
		c.q.Dir = dir
		got, err := newRepoDeps(c.version).RepoMissing(c.q)
		if err != nil || got != c.want {
			t.Errorf("%s: %+v, %v; want %+v", name, got, err, c.want)
		}
	}
	if _, err := newRepoDeps("dev").RepoMissing(app.RepoRequest{Dir: dir, Pin: "a b"}); model.CodeOf(err) != model.CodeUsage {
		t.Errorf("bad pin: %v, want usage", err)
	}
}

func TestRepoCancelledWritesNothing(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	dir := filepath.Join(t.TempDir(), "ws")
	if _, _, err := newRepoDeps("v1.2.3").Repo(ctx, app.RepoRequest{Dir: dir}); model.CodeOf(err) != model.CodeCancelled {
		t.Errorf("cancelled: %v", err)
	}
	if exists(t, dir) {
		t.Error("a cancelled run wrote files")
	}
}

func TestRepoNoCIWritesNoWorkflows(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ws")
	res, _, err := runRepo(t, "v1.2.3", app.RepoRequest{Dir: dir, NoCI: true, NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	if slicesContainsPrefix(res.Created, ".github/") {
		t.Errorf(".github files with --no-ci: %v", res.Created)
	}
	if exists(t, filepath.Join(dir, ".github")) {
		t.Error("a .github folder was written with --no-ci")
	}
	if !exists(t, filepath.Join(dir, "README.md")) {
		t.Error("the rest was not written")
	}
}

func TestRepoDryRunWritesNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ws")
	res, warnings, err := runRepo(t, "dev", app.RepoRequest{Dir: dir, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if !res.DryRun || len(res.Created) == 0 || !res.GitInitialized || len(warnings) != 1 {
		t.Errorf("result: %+v warnings: %v", res, warnings)
	}
	if exists(t, dir) {
		t.Error("a dry run wrote into the folder")
	}
}

func TestRepoSecondRunKeepsFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ws")
	if _, _, err := runRepo(t, "v1.2.3", app.RepoRequest{Dir: dir, NoGit: true}); err != nil {
		t.Fatal(err)
	}
	before := readFile(t, filepath.Join(dir, "README.md"))
	res, _, err := runRepo(t, "v1.2.3", app.RepoRequest{Dir: dir, NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Created) != 0 || len(res.Updated) != 0 || len(res.Skipped) == 0 {
		t.Errorf("second run: %+v", res)
	}
	if got := readFile(t, filepath.Join(dir, "README.md")); got != before {
		t.Error("README.md changed on the second run")
	}
}

func TestRepoRefusesABadPin(t *testing.T) {
	_, _, err := runRepo(t, "v1.2.3", app.RepoRequest{Dir: filepath.Join(t.TempDir(), "ws"), Pin: "a b", NoGit: true})
	if model.CodeOf(err) != model.CodeUsage {
		t.Errorf("bad pin: %v, want usage", err)
	}
}

func slicesContainsPrefix(list []string, prefix string) bool {
	for _, s := range list {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return false
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path) // #nosec G304 -- a test folder
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func TestRepoWritesForAgents(t *testing.T) {
	skill := filepath.Join(".claude", "skills", "packdex", "SKILL.md")
	dir := filepath.Join(t.TempDir(), "ws")
	if _, _, err := runRepo(t, "v1.2.3", app.RepoRequest{Dir: dir, NoGit: true, NoSkills: true}); err != nil {
		t.Fatal(err)
	}
	if !exists(t, filepath.Join(dir, "AGENTS.md")) || exists(t, filepath.Join(dir, skill)) {
		t.Fatal("want AGENTS.md and no skill with NoSkills")
	}
	if _, _, err := runRepo(t, "v1.2.3", app.RepoRequest{Dir: dir, NoGit: true}); err != nil {
		t.Fatal(err)
	}
	if !exists(t, filepath.Join(dir, skill)) {
		t.Fatal("a later run did not add the skill")
	}
	if err := os.WriteFile(filepath.Join(dir, skill), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, _, err := runRepo(t, "v1.2.3", app.RepoRequest{Dir: dir, NoGit: true, UpdateSkills: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Updated) != 1 || res.Updated[0] != filepath.ToSlash(skill) {
		t.Errorf("updated: %v", res.Updated)
	}
}

func TestRepoSkillFlagsConflict(t *testing.T) {
	_, _, err := runRepo(t, "v1.2.3", app.RepoRequest{Dir: t.TempDir(), NoSkills: true, UpdateSkills: true})
	if model.CodeOf(err) != model.CodeUsage {
		t.Errorf("--no-skills with --update-skills: %v, want usage", err)
	}
}

func TestRepoWarnsAboutALinkedSkillFolder(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, ".claude")); err != nil {
		t.Fatal(err)
	}
	res, warnings, err := runRepo(t, "v1.2.3", app.RepoRequest{Dir: dir, NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 || warnings[0].Code != app.WarnRepoSkill || slicesContainsPrefix(res.Created, ".claude/") {
		t.Errorf("linked skill folder: %v, created %v", warnings, res.Created)
	}
}
