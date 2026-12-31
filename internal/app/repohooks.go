package app

import (
	"bytes"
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

func isHook(path string) bool { return strings.HasPrefix(path, workspace.HooksFolder+"/") }

// repoHooks turns the Git hooks of the workspace on and records it in res. It
// sets core.hooksPath only in a repository that this run initialized: in any
// other one the user may have hooks of their own. It never fails the command,
// since the workspace is written by then.
func repoHooks(q RepoRequest, plan *workspace.Plan, res *RepoResult) []model.Warning {
	exe, err := exec.LookPath("git")
	if q.NoHooks || err != nil || !res.GitInitialized && workspace.GitRoot(q.Dir) == "" {
		return nil
	}
	git := func(args ...string) (string, error) {
		cmd := exec.Command(exe, args...) //nolint:gosec // fixed commands in the chosen folder
		cmd.Dir = existingFolder(q.Dir)   // a dry run may not have made it
		cmd.Env = install.GitEnv(q.Environ)
		out, err := cmd.Output()
		return strings.TrimRight(string(out), "\r\n"), err
	}

	path := workspace.HooksFolder
	if !res.GitInitialized {
		// Git reads a relative hooksPath from the top of the repository.
		prefix, err := git("rev-parse", "--show-prefix")
		if err != nil {
			return hooksWarning("Git cannot read the repository, so the hooks were not turned on")
		}
		path = prefix + path
	}
	res.HooksPath = path

	// Exit status 1 means that nothing is set.
	current, err := git("config", "--get", "core.hooksPath")
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
		return hooksWarning("Git cannot read its settings, so the hooks were not turned on")
	}
	switch {
	case current == path:
		res.HooksEnabled = true
	case current != "":
		return hooksWarning(fmt.Sprintf("core.hooksPath is already %s: it stays, and the hooks in %s do not run", current, path))
	case !res.GitInitialized:
	case !onlyTemplateHooks(q.Dir, plan):
		return hooksWarning(path + " holds files that packdex did not write, so the hooks were not turned on")
	case q.DryRun:
		res.HooksEnabled = true
	default:
		if _, err := git("config", "core.hooksPath", path); err != nil {
			return hooksWarning("git config failed, so the hooks were not turned on")
		}
		res.HooksEnabled = true
	}
	return nil
}

func hooksWarning(message string) []model.Warning {
	return []model.Warning{{Code: WarnRepoHooks, Message: message, Entries: nil}}
}

// existingFolder is dir, or the nearest folder above it that exists.
func existingFolder(dir string) string {
	for {
		if info, err := os.Stat(dir); err == nil && info.IsDir() || filepath.Dir(dir) == dir {
			return dir
		}
		dir = filepath.Dir(dir)
	}
}

// onlyTemplateHooks says that turning the hooks on runs nothing that was in the
// folder before: each file in it is a hook of the template, unchanged.
func onlyTemplateHooks(dir string, plan *workspace.Plan) bool {
	entries, err := os.ReadDir(filepath.Join(dir, workspace.HooksFolder))
	if errors.Is(err, fs.ErrNotExist) {
		return true // a dry run
	}
	if err != nil {
		return false
	}
	return !slices.ContainsFunc(entries, func(e fs.DirEntry) bool {
		name := workspace.HooksFolder + "/" + e.Name()
		data, err := os.ReadFile(filepath.Join(dir, workspace.HooksFolder, e.Name())) // #nosec G304 -- inside the chosen folder
		return err != nil || !slices.ContainsFunc(plan.Items, func(item workspace.Planned) bool {
			return item.Path == name && bytes.Equal(item.Data, data)
		})
	})
}
