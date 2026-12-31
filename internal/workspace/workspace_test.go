package workspace_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/workspace"
)

func plan(t *testing.T, dir, pin string) *workspace.Plan {
	t.Helper()
	p, err := workspace.NewPlan(dir, pin)
	if err != nil {
		t.Fatalf("NewPlan: %v", err)
	}
	return p
}

func apply(t *testing.T, dir, pin string) *workspace.Plan {
	t.Helper()
	p := plan(t, dir, pin)
	if err := p.Apply(); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	return p
}

func decision(t *testing.T, p *workspace.Plan, path string) workspace.Decision {
	t.Helper()
	for _, item := range p.Items {
		if item.Path == path {
			return item.Decision
		}
	}
	t.Fatalf("no plan item for %s", path)
	return 0
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path) // #nosec G304 -- a test folder
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func TestPlanCreatesEverything(t *testing.T) {
	dir := t.TempDir()
	p := apply(t, dir, "v1.2.3")
	if len(p.Items) == 0 {
		t.Fatal("the plan is empty")
	}
	for _, item := range p.Items {
		if item.Decision != workspace.Create {
			t.Errorf("%s: first plan is %v, want create", item.Path, item.Decision)
		}
		if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(item.Path))); err != nil {
			t.Errorf("%s was not written: %v", item.Path, err)
		}
	}
}

func TestEveryFileHasThePlaceholderReplaced(t *testing.T) {
	dir := t.TempDir()
	apply(t, dir, "v1.2.3")
	found := false
	for _, item := range plan(t, dir, "v1.2.3").Items {
		path := filepath.Join(dir, filepath.FromSlash(item.Path))
		if data := read(t, path); strings.Contains(data, workspace.RefPlaceholder) {
			t.Errorf("%s still holds the placeholder", item.Path)
		}
		if item.Path == ".github/actions/setup-packdex/action.yml" {
			found = true
			if got := read(t, path); !strings.Contains(got, "packdex@'v1.2.3'") {
				t.Errorf("action.yml does not install v1.2.3:\n%s", got)
			}
		}
	}
	if !found {
		t.Fatal("no setup action in the plan")
	}
}

func TestWithoutPinThePlaceholderSurvives(t *testing.T) {
	dir := t.TempDir()
	apply(t, dir, "")
	data := read(t, filepath.Join(dir, ".github", "actions", "setup-packdex", "action.yml"))
	if !strings.Contains(data, workspace.RefPlaceholder) {
		t.Error("the placeholder was replaced without a pin")
	}
}

func TestScriptsAreExecutable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no executable bit")
	}
	dir := t.TempDir()
	p := apply(t, dir, "")
	for _, item := range p.Items {
		info, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(item.Path)))
		if err != nil {
			t.Fatal(err)
		}
		want := workspace.TextMode
		if isScript(item.Path) {
			want = workspace.ScriptMode
		}
		if info.Mode().Perm() != want {
			t.Errorf("%s: mode %v, want %v", item.Path, info.Mode().Perm(), want)
		}
	}
}

func TestSecondRunKeepsEverything(t *testing.T) {
	dir := t.TempDir()
	apply(t, dir, "v1.2.3")
	p := plan(t, dir, "v1.2.3")
	for _, item := range p.Items {
		if item.Decision != workspace.Skip {
			t.Errorf("%s: second plan is %v, want skip", item.Path, item.Decision)
		}
	}
}

// TestPinIsFilledInLater: a pin changes the ref of an existing setup action and
// keeps what the user edited around it.
func TestPinIsFilledInLater(t *testing.T) {
	dir := t.TempDir()
	apply(t, dir, "")
	if got := workspace.InstalledRef(dir); got != "" {
		t.Fatalf("InstalledRef without a pin: %q", got)
	}
	path := filepath.Join(dir, filepath.FromSlash(workspace.SetupAction))
	edited := read(t, path) + "# mine\n"
	if err := os.WriteFile(path, []byte(edited), 0o644); err != nil { //nolint:gosec // a test file
		t.Fatal(err)
	}
	old := workspace.RefPlaceholder
	for _, pin := range []string{"v1.2.3", "abc1234"} {
		if got := decision(t, apply(t, dir, pin), workspace.SetupAction); got != workspace.Update {
			t.Fatalf("%s: %v, want update", pin, got)
		}
		edited = strings.ReplaceAll(edited, "'"+old+"'", "'"+pin+"'")
		if got := read(t, path); got != edited || workspace.InstalledRef(dir) != pin {
			t.Fatalf("after pin %s:\n%s", pin, got)
		}
		old = pin
	}
	if got := decision(t, plan(t, dir, ""), workspace.SetupAction); got != workspace.Skip {
		t.Errorf("without a pin: %v, want skip", got)
	}
}

func TestIgnoreFilesGainMissingLines(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("*.log\n"), 0o644); err != nil { //nolint:gosec // a test file
		t.Fatal(err)
	}
	p := plan(t, dir, "")
	if got := decision(t, p, ".gitignore"); got != workspace.Update {
		t.Fatalf(".gitignore: %v, want update", got)
	}
	if got := decision(t, p, ".gitattributes"); got != workspace.Create {
		t.Fatalf(".gitattributes: %v, want create", got)
	}
	if err := p.Apply(); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(dir, ".gitignore")); !strings.Contains(got, "*.log\n") || !strings.Contains(got, "/website/\n") || strings.Contains(got, "\n\n") {
		t.Errorf("the old line was lost or the new one missing:\n%s", got)
	}
	p = plan(t, dir, "")
	if got := decision(t, p, ".gitignore"); got != workspace.Skip {
		t.Errorf(".gitignore after merge: %v, want skip", got)
	}
}

func TestRef(t *testing.T) {
	tests := []struct {
		version string
		ref     string
		ok      bool
	}{
		{"1.2.3", "v1.2.3", true},
		{"v1.2.3", "v1.2.3", true},
		{"1.2.3-rc.1", "v1.2.3-rc.1", true},
		{"v1.2.3+build.5", "v1.2.3+build.5", true},
		{"v0.0.0-20260102030405-abcdef01234", "v0.0.0-20260102030405-abcdef01234", true},
		{"v1.2.3-0.20260102030405-abcdef01234", "v1.2.3-0.20260102030405-abcdef01234", true},
		{"v1.2.3-4-gabc1234", "abc1234", true},
		{"v1.2.3-4-gabc1234-dirty", "", false},
		{"abc1234", "abc1234", true},
		{"abcdef0123456789abcdef0123456789abcdef01", "abcdef0123456789abcdef0123456789abcdef01", true},
		{"dev", "", false},
		{"1.2.3-dirty", "", false},
		{"+dirty", "", false},
		{"1.2.3-snapshot", "", false},
		{"", "", false},
		{"not a version", "", false},
		{"test", "", false},
		{"$(whoami)", "", false},
	}
	for _, tt := range tests {
		ref, ok := workspace.Ref(tt.version)
		if ref != tt.ref || ok != tt.ok {
			t.Errorf("Ref(%q) = %q, %v; want %q, %v", tt.version, ref, ok, tt.ref, tt.ok)
		}
	}
}

func TestCheckRef(t *testing.T) {
	for _, good := range []string{"v1.2.3", "abc1234", "v1.2.3-0.20260102030405-abcdef01234", "__PACKDEX_REF__", "v1.2.3+incompatible"} {
		if err := workspace.CheckRef(good); err != nil {
			t.Errorf("CheckRef(%q) = %v, want nil", good, err)
		}
	}
	for _, bad := range []string{"", "v 1.2.3", "a;b", "a$b", "a`b`", "a|b", "../x", "v1.2.3\tx"} {
		if err := workspace.CheckRef(bad); model.CodeOf(err) != model.CodeUsage {
			t.Errorf("CheckRef(%q) = %v, want usage", bad, err)
		}
	}
}

func TestPlanRefusesABadPin(t *testing.T) {
	if _, err := workspace.NewPlan(t.TempDir(), "a b"); model.CodeOf(err) != model.CodeUsage {
		t.Errorf("NewPlan with a bad pin: %v, want usage", err)
	}
}

func TestPlanRefusesAFileTarget(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "file")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil { //nolint:gosec // a test file
		t.Fatal(err)
	}
	if _, err := workspace.NewPlan(path, ""); model.CodeOf(err) != model.CodeUsage {
		t.Errorf("NewPlan on a file: %v, want usage", err)
	}
}

func TestPlanRefusesSymlinks(t *testing.T) {
	dir := t.TempDir()
	other := t.TempDir()
	if err := os.Symlink(other, filepath.Join(dir, "scripts")); err != nil {
		t.Fatal(err)
	}
	if _, err := workspace.NewPlan(dir, ""); model.CodeOf(err) != model.CodeUnsafePath {
		t.Errorf("NewPlan over a symlinked folder: %v, want unsafe_path", err)
	}
	if err := os.Remove(filepath.Join(dir, "scripts")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, filepath.Join(dir, "README.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := workspace.NewPlan(dir, ""); model.CodeOf(err) != model.CodeUnsafePath {
		t.Errorf("NewPlan over a symlinked file: %v, want unsafe_path", err)
	}
}

func TestApplyRefusesAFileThatAppeared(t *testing.T) {
	dir := t.TempDir()
	p := plan(t, dir, "")
	path := filepath.Join(dir, "README.md")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil { //nolint:gosec // a test file
		t.Fatal(err)
	}
	if err := p.Apply(); model.CodeOf(err) != model.CodeConflict {
		t.Errorf("Apply over a new file: %v, want conflict", err)
	}
}

func isScript(path string) bool {
	return strings.HasSuffix(path, ".sh") || strings.HasPrefix(path, workspace.HooksFolder+"/")
}

// TestScriptsAreBash3 checks every script with the shell that macOS CI uses.
func TestScriptsAreBash3(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash on PATH")
	}
	dir := t.TempDir()
	p := apply(t, dir, "")
	for _, item := range p.Items {
		if !isScript(item.Path) {
			continue
		}
		cmd := exec.Command(bash, "-n", filepath.Join(dir, filepath.FromSlash(item.Path))) //nolint:gosec // a fixed script in a test folder
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s does not parse: %s", item.Path, out)
		}
	}
}

func TestListPacksRunsOnAnEmptyWorkspace(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash on PATH")
	}
	dir := t.TempDir()
	apply(t, dir, "")
	cmd := exec.Command(bash, "scripts/list-packs.sh") //nolint:gosec // a fixed script in a test folder
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("list-packs.sh: %v: %s", err, out)
	}
}

func TestWorkflowsCallTheSetupAction(t *testing.T) {
	dir := t.TempDir()
	p := apply(t, dir, "v1.2.3")
	for _, item := range p.Items {
		if !strings.HasPrefix(item.Path, ".github/workflows/") {
			continue
		}
		data := read(t, filepath.Join(dir, filepath.FromSlash(item.Path)))
		if !strings.Contains(data, "uses: ./.github/actions/setup-packdex") {
			t.Errorf("%s does not call the setup action", item.Path)
		}
		if !strings.Contains(data, "bash scripts/") {
			t.Errorf("%s does not run a script with bash", item.Path)
		}
	}
	site := read(t, filepath.Join(dir, ".github", "workflows", "site.yml"))
	if !strings.Contains(site, "deploy-pages") || !strings.Contains(site, "github.event.repository.private == false") {
		t.Error("site.yml does not publish through Pages for public repositories only")
	}
}

// TestActionsArePinned: a tag can be moved, a commit cannot.
func TestActionsArePinned(t *testing.T) {
	uses := regexp.MustCompile(`uses: (\S+)`)
	pinned := regexp.MustCompile(`^(\./.+|[^@]+@[0-9a-f]{40})$`)
	for _, item := range plan(t, t.TempDir(), "v1.2.3").Items {
		if !strings.HasPrefix(item.Path, ".github/") {
			continue
		}
		for _, m := range uses.FindAllStringSubmatch(string(item.Data), -1) {
			if !pinned.MatchString(m[1]) {
				t.Errorf("%s uses %s, which is not pinned to a commit", item.Path, m[1])
			}
		}
	}
}

func TestGoVersionMatchesGoMod(t *testing.T) {
	data, err := os.ReadFile("../../go.mod") // #nosec G304 -- the repository's own go.mod
	if err != nil {
		t.Skipf("no go.mod beside the package: %v", err)
	}
	re := regexp.MustCompile(`(?m)^go (\S+)`)
	m := re.FindStringSubmatch(string(data))
	if m == nil {
		t.Fatal("go.mod has no go directive")
	}
	if m[1] != workspace.GoVersion {
		t.Errorf("action installs Go %s, but go.mod says %s", workspace.GoVersion, m[1])
	}
}

func TestEveryAssetIsPlanned(t *testing.T) {
	// The plan must not lose a template file, or packdex repo writes a
	// workspace that misses it.
	embedded := map[string]bool{}
	err := filepath.WalkDir(filepath.Join("..", "workspace", "assets"), func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			rel, err := filepath.Rel(filepath.Join("..", "workspace", "assets"), path)
			if err != nil {
				return err
			}
			embedded[filepath.ToSlash(rel)] = true
		}
		return nil
	})
	if err != nil {
		t.Skipf("no assets folder beside the test: %v", err)
	}
	p := plan(t, t.TempDir(), "")
	for _, item := range p.Items {
		if !embedded[item.Path] {
			t.Errorf("%s is planned but not in the assets folder", item.Path)
		}
		delete(embedded, item.Path)
	}
	for path := range embedded {
		t.Errorf("%s is in the assets folder but not planned", path)
	}
}

func TestItemsAreSorted(t *testing.T) {
	p := plan(t, t.TempDir(), "")
	var got []string
	for _, item := range p.Items {
		got = append(got, item.Path)
	}
	if !slices.IsSorted(got) {
		t.Errorf("plan items are not sorted: %v", got)
	}
}
