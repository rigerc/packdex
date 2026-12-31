package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rigerc/packdex/internal/install"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/workspace"
)

// WarnRepoPin says that CI cannot install packdex until a pin is given.
// WarnRepoGit says that git init was skipped because Git is not installed.
// WarnRepoSkill says that a skill folder is behind a symlink and was left out.
// WarnRepoHooks says why the Git hooks of the workspace were not turned on.
const (
	WarnRepoPin   model.Code = "repo_pin_missing"
	WarnRepoGit   model.Code = "repo_git_missing"
	WarnRepoSkill model.Code = "repo_skill_linked"
	WarnRepoHooks model.Code = "repo_hooks_off"
)

// RepoRequest describes packdex repo. Dir is absolute.
type RepoRequest struct {
	Dir          string
	Pages        bool   // add the GitHub Pages workflow, which publishes
	Pin          string // packdex ref for CI; "" derives it from the version
	NoCI         bool   // write no .github files
	NoGit        bool   // do not run git init
	NoSkills     bool   // write no agent skill
	NoHooks      bool   // write no Git hooks and leave core.hooksPath alone
	UpdateSkills bool   // bring an agent skill that is there up to date
	DryRun       bool   // plan and report, write nothing
	Environ      []string
}

// RepoResult says what repo did or would do.
type RepoResult struct {
	Dir     string   `json:"dir"`
	Created []string `json:"created"`
	Updated []string `json:"updated"`
	Skipped []string `json:"skipped"`
	// Pin is the ref that CI installs, or "" when none was found and a warning
	// says so.
	Pin string `json:"pin,omitempty"`
	// GitInitialized says that git init ran, or would run with --dry-run.
	GitInitialized bool `json:"git_initialized"`
	// HooksPath is the core.hooksPath that runs the hooks of the workspace, or ""
	// without hooks or a repository. HooksEnabled says that Git has it, or would
	// with --dry-run.
	HooksPath    string `json:"hooks_path,omitempty"`
	HooksEnabled bool   `json:"hooks_enabled"`
	DryRun       bool   `json:"dry_run"`
}

// RepoMissing says what a request leaves open, for a prompt to fill in.
type RepoMissing struct {
	Pin   bool // CI would install nothing: no ref was given, found or written before
	Pages bool // the Pages workflow is not there and was not asked for
}

// RepoMissing checks the request, so that nothing is asked for a folder that
// Repo refuses, and says what is worth asking.
func (d *Deps) RepoMissing(q RepoRequest) (RepoMissing, error) {
	if err := checkRepo(q); err != nil {
		return RepoMissing{Pin: false, Pages: false}, err
	}
	if q.NoCI {
		return RepoMissing{Pin: false, Pages: false}, nil
	}
	_, err := os.Lstat(filepath.Join(q.Dir, filepath.FromSlash(workspace.SiteWorkflow)))
	return RepoMissing{Pin: d.repoPin(q) == "", Pages: !q.Pages && errors.Is(err, fs.ErrNotExist)}, nil
}

func checkRepo(q RepoRequest) error {
	if q.Pages && q.NoCI {
		return usage("--no-ci leaves out the workflows that --pages adds", "Drop one of the two flags")
	}
	if q.NoSkills && q.UpdateSkills {
		return usage("--no-skills leaves out the agent skill that --update-skills updates", "Drop one of the two flags")
	}
	if _, err := FindPack(q.Dir); err == nil {
		return usage(q.Dir+" is in or below a pack", "Create the workspace next to it, not inside a pack")
	}
	if info, err := os.Lstat(q.Dir); err == nil && !info.IsDir() {
		return usage(q.Dir+" is not a folder", "Choose a folder for the workspace, or run packdex repo in a new one")
	}
	if q.Pin != "" {
		return workspace.CheckRef(q.Pin)
	}
	return nil
}

// Repo writes a workspace for several packs into a folder. It never overwrites
// a file: existing ones are kept, .gitignore and .gitattributes only gain
// missing lines, the setup action only gets another pin, and the agent skill
// only changes with UpdateSkills. It turns the Git hooks on only in a repository
// that it initialized itself. It refuses to run in or below a pack.
func (d *Deps) Repo(ctx context.Context, q RepoRequest) (RepoResult, []model.Warning, error) {
	res := RepoResult{Dir: q.Dir, Created: []string{}, Updated: []string{}, Skipped: []string{}, DryRun: q.DryRun}
	if err := checkRepo(q); err != nil {
		return res, nil, err
	}
	var warnings []model.Warning
	if !q.NoCI {
		res.Pin = d.repoPin(q)
		if res.Pin == "" {
			warnings = append(warnings, model.Warning{
				Code:    WarnRepoPin,
				Message: fmt.Sprintf("packdex %s has no version to pin: give --pin <tag-or-commit>, or CI fails at the setup step", d.Version),
				Entries: nil,
			})
		}
	}

	plan, err := workspace.NewPlan(q.Dir, res.Pin)
	if err != nil {
		return res, warnings, err
	}
	plan.Items = slices.DeleteFunc(plan.Items, func(item workspace.Planned) bool {
		return q.NoCI && strings.HasPrefix(item.Path, ".github/") || !q.Pages && item.Path == workspace.SiteWorkflow ||
			q.NoHooks && (isHook(item.Path) || item.Path == workspace.RebuildScript)
	})
	if !q.NoSkills {
		linked, err := plan.AddSkills(q.UpdateSkills)
		if err != nil {
			return res, warnings, err
		}
		for _, dir := range linked {
			warnings = append(warnings, model.Warning{
				Code:    WarnRepoSkill,
				Message: dir + " is behind a symlink: the agent skill was not written there",
				Entries: nil,
			})
		}
	}
	for _, item := range plan.Items {
		switch item.Decision {
		case workspace.Create:
			res.Created = append(res.Created, item.Path)
		case workspace.Update:
			res.Updated = append(res.Updated, item.Path)
		default:
			res.Skipped = append(res.Skipped, item.Path)
		}
	}

	if err := ctx.Err(); err != nil {
		return res, warnings, &model.Error{Code: model.CodeCancelled, Message: "cancelled", Hint: "", Entries: nil, Err: err}
	}
	git := !q.NoGit && workspace.GitRoot(q.Dir) == ""
	res.GitInitialized = git
	if q.DryRun {
		return res, append(warnings, repoHooks(q, plan, &res)...), nil
	}
	if git {
		if err := os.MkdirAll(q.Dir, 0o750); err != nil {
			return res, warnings, ioError("cannot create "+q.Dir, err)
		}
		initialized, gitWarnings, err := gitInit(q.Dir, q.Environ)
		warnings = append(warnings, gitWarnings...)
		if err != nil {
			return res, warnings, err
		}
		res.GitInitialized = initialized
	}
	if err := plan.Apply(); err != nil {
		return res, warnings, err
	}
	return res, append(warnings, repoHooks(q, plan, &res)...), nil
}

// repoPin resolves the ref that CI installs. An explicit pin stands, then the
// one a workspace already has; else it comes from the running packdex, which a
// dev or dirty build cannot give.
func (d *Deps) repoPin(q RepoRequest) string {
	if q.Pin != "" {
		return q.Pin
	}
	if pin := workspace.InstalledRef(q.Dir); pin != "" {
		return pin
	}
	pin, _ := workspace.Ref(d.Version)
	return pin
}

// gitInit runs git init in dir. Without Git the workspace is still written, and
// a warning says what was skipped.
func gitInit(dir string, environ []string) (bool, []model.Warning, error) {
	exe, err := exec.LookPath("git")
	if err != nil {
		return false, []model.Warning{{
			Code:    WarnRepoGit,
			Message: "Git is not installed: the workspace files were written, but no repository was initialized",
			Entries: nil,
		}}, nil
	}
	cmd := exec.Command(exe, "init") //nolint:gosec // a fixed command in the chosen folder
	cmd.Dir = dir
	cmd.Env = install.GitEnv(environ)
	if out, err := cmd.CombinedOutput(); err != nil {
		message := fmt.Sprintf("git init failed: %s", strings.TrimSpace(string(out)))
		return false, nil, &model.Error{Code: model.CodeInternal, Message: message, Hint: "Run git init yourself, or use --no-git", Entries: nil, Err: err}
	}
	return true, nil, nil
}
