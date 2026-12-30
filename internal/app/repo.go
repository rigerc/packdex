package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/rigerc/packdex/internal/install"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/workspace"
)

// WarnRepoPin says that CI cannot install packdex until a pin is given.
// WarnRepoGit says that git init was skipped because Git is not installed.
const (
	WarnRepoPin model.Code = "repo_pin_missing"
	WarnRepoGit model.Code = "repo_git_missing"
)

// RepoRequest describes packdex repo. Dir is absolute.
type RepoRequest struct {
	Dir     string
	Pages   bool   // add the GitHub Pages workflow, which publishes
	Pin     string // packdex ref for CI; "" derives it from the version
	NoCI    bool   // write no .github files
	NoGit   bool   // do not run git init
	DryRun  bool   // plan and report, write nothing
	Environ []string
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
	DryRun         bool `json:"dry_run"`
}

// Repo writes a workspace for several packs into a folder. It never overwrites
// a file: existing ones are kept, and .gitignore and .gitattributes only gain
// missing lines. It refuses to run in or below a pack.
func (d *Deps) Repo(_ context.Context, q RepoRequest) (RepoResult, []model.Warning, error) {
	res := RepoResult{Dir: q.Dir, Created: []string{}, Updated: []string{}, Skipped: []string{}, DryRun: q.DryRun}
	if q.Pages && q.NoCI {
		return res, nil, usage("--no-ci leaves out the workflows that --pages adds", "Drop one of the two flags")
	}
	if _, err := FindPack(q.Dir); err == nil {
		return res, nil, usage(q.Dir+" is in or below a pack", "Create the workspace next to it, not inside a pack")
	}
	if info, err := os.Lstat(q.Dir); err == nil && !info.IsDir() {
		return res, nil, usage(q.Dir+" is not a folder", "Choose a folder for the workspace, or run packdex repo in a new one")
	}
	pin, warnings := d.repoPin(q.Pin)
	res.Pin = pin

	plan, err := workspace.NewPlan(q.Dir, pin)
	if err != nil {
		return res, warnings, err
	}
	if q.NoCI {
		kept := plan.Items[:0]
		for _, item := range plan.Items {
			if strings.HasPrefix(item.Path, ".github/") {
				continue
			}
			kept = append(kept, item)
		}
		plan.Items = kept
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

	git := !q.NoGit && !hasGit(q.Dir)
	res.GitInitialized = git
	if q.DryRun {
		return res, warnings, nil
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
	return res, warnings, nil
}

// repoPin resolves the ref that CI installs. An explicit pin stands; else it
// comes from the running packdex, which a dev or dirty build cannot give.
func (d *Deps) repoPin(explicit string) (string, []model.Warning) {
	if explicit != "" {
		return explicit, nil // NewPlan validates the characters
	}
	pin, ok := workspace.Ref(d.Version)
	if ok {
		return pin, nil
	}
	return "", []model.Warning{{
		Code:    WarnRepoPin,
		Message: fmt.Sprintf("packdex %s has no version to pin: give --pin <tag-or-commit>, or CI fails at the setup step", d.Version),
		Entries: nil,
	}}
}

// hasGit reports whether dir or a folder above it is already a repository.
func hasGit(dir string) bool {
	for cur := dir; ; cur = filepath.Dir(cur) {
		if _, err := os.Lstat(filepath.Join(cur, ".git")); err == nil {
			return true
		} else if !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, fs.ErrInvalid) {
			// Unreadable or odd: let git init decide what happens.
			return false
		}
		if filepath.Dir(cur) == cur {
			return false
		}
	}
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
