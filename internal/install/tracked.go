package install

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/rigerc/packdex/internal/model"
)

const trackedTimeout = 30 * time.Second

// lstatLocal inspects .packdex/local.toml of packDir without following links.
// The info is nil when there is no file. Links are refused, since a repository
// can commit one that leads to a file it tracks or to one outside the pack.
func lstatLocal(packDir string) (fs.FileInfo, error) {
	meta := filepath.Join(packDir, metaDir)
	path := filepath.Join(meta, localName)
	linked := func(name, why string) error {
		return fail(model.CodeUnsafePath, "Replace it with a normal file or folder of your own", nil, "%s %s", name, why)
	}
	for _, name := range []string{meta, path} {
		info, err := os.Lstat(name)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		if err != nil {
			return nil, ioFail(err, "cannot inspect %s", name)
		}
		switch {
		case name == meta && !info.IsDir():
			return nil, linked(name, "is not a normal folder")
		case name == path && (info.IsDir() || info.Mode()&fs.ModeSymlink != 0):
			return nil, linked(name, "is not a normal file")
		case name == path:
			// A repository here, such as a submodule, is tracked content.
			if _, err := os.Lstat(filepath.Join(meta, ".git")); err == nil {
				return nil, linked(meta, "is a Git repository, so local.toml may be tracked in it")
			}
			return info, nil
		}
	}
	return nil, nil
}

// repositoryOf returns the closest folder at or above dir that holds .git, or
// "". A clone always has one, so without it no git process is needed.
func repositoryOf(dir string) string {
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// gitPathspecs are variables that change what a pathspec matches.
var gitPathspecs = []string{
	"GIT_LITERAL_PATHSPECS", "GIT_GLOB_PATHSPECS", "GIT_NOGLOB_PATHSPECS", "GIT_ICASE_PATHSPECS",
}

// queryEnv is gitEnv for reading a repository that is not packdex's own: no
// transport and no lazy fetch, so its config cannot start a remote helper.
func queryEnv(base []string) []string {
	env := slices.DeleteFunc(gitEnv(base), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(gitPathspecs, name)
	})
	// The last value of a variable wins.
	return append(env, "GIT_ALLOW_PROTOCOL=none", "GIT_NO_LAZY_FETCH=1", "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C")
}

// refuseTracked fails unless Git can be shown not to track the local.toml that
// local describes.
func refuseTracked(packDir string, local fs.FileInfo, opts GitOptions) error {
	path := filepath.Join(packDir, metaDir, localName)
	repo, name, hint, err := trackedAs(packDir, localName, local, opts)
	switch {
	case hint != "":
		return fail(model.CodeUnsafePath, hint, err,
			"cannot check that Git does not track %s, and %s is a Git repository", path, repo)
	case err != nil:
		return err
	case name != "":
		return fail(model.CodeUnsafePath,
			"Run git rm --cached "+name+" in "+repo+", then check or delete the file and add .packdex/ to .gitignore",
			nil, "%s is tracked by Git, so a cloned pack could choose the folder packdex writes to", path)
	}
	return nil
}

// GitTracks reports whether the repository around packDir holds file, so that a
// clone of the pack brings it along. An error means that this cannot be told.
func GitTracks(packDir, file string, env []string) (bool, error) {
	info, err := os.Lstat(file)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, ioFail(err, "cannot inspect %s", file)
	}
	_, name, _, err := trackedAs(packDir, filepath.Base(file), info, GitOptions{URL: "", Ref: "", Git: "", Env: env})
	return name != "", err
}

// trackedAs returns the name under which the repository around packDir tracks
// the file described by info, whose base name is base. Index entries are compared
// as files, not as names, so a file system that ignores case or normalises names
// cannot hide one. A hint is set when Git cannot answer.
func trackedAs(packDir, base string, info fs.FileInfo, opts GitOptions) (repo, name, hint string, err error) {
	abs, err := filepath.Abs(packDir)
	if err == nil {
		abs, err = filepath.EvalSymlinks(abs)
	}
	if err != nil {
		return "", "", "", ioFail(err, "cannot resolve %s", packDir)
	}
	repo = repositoryOf(abs)
	if repo == "" {
		return "", "", "", nil
	}
	exe := opts.Git
	if exe == "" {
		exe = "git"
	}
	exe, err = exec.LookPath(exe)
	if err != nil {
		return repo, "", "Install Git and put it on PATH, or delete the file", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), trackedTimeout)
	defer cancel()
	g := gitRunner{ctx: ctx, exe: exe, env: queryEnv(opts.Env), remote: ""}
	// Started where .git is, so nothing below it can pose as the repository.
	// The repository's config must not run programs.
	listed, err := g.output("-C", repo, "-c", "core.fsmonitor=false", "-c", "core.hooksPath="+os.DevNull,
		"ls-files", "-z", "--cached", "--", ":(top,icase,glob)**/"+base)
	if err != nil {
		return repo, "", "Repair the repository, or delete the file", err
	}
	for entry := range strings.SplitSeq(listed, "\x00") {
		if entry == "" {
			continue
		}
		tracked, err := os.Stat(filepath.Join(repo, filepath.FromSlash(entry)))
		if err == nil && os.SameFile(tracked, info) {
			return repo, entry, "", nil
		}
	}
	return repo, "", "", nil
}
