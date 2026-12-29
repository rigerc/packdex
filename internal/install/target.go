package install

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/rigerc/packdex/internal/model"
)

// Resolver returns a path with its symlinks followed, as far as it exists.
type Resolver func(path string) (string, error)

// TargetQuery is what decides the game folder of an install or capture.
type TargetQuery struct {
	Side model.Side
	To   string // --to
	// PackDir is the pack folder; "" outside one, and for a Git source.
	PackDir  string
	Local    Local    // local.toml of PackDir
	WorkDir  string   // absolute current folder
	Resolver Resolver // nil means ResolvePath
}

// TargetOrigin says which rule chose the folder.
type TargetOrigin string

// Target rules, in order.
const (
	TargetFlag       TargetOrigin = "to"
	TargetRemembered TargetOrigin = "local"
	TargetRun        TargetOrigin = "run"
	TargetCurrent    TargetOrigin = "current"
)

// Target is the chosen game folder.
type Target struct {
	Dir    string
	Origin TargetOrigin
}

// SelectTarget picks --to, then the remembered folder, then run/<side> inside a
// pack folder, else the current folder, and checks it is safe to install into.
// It changes nothing; the caller remembers --to with Local.Set and WriteLocal.
func SelectTarget(q TargetQuery) (Target, error) {
	t := Target{Dir: q.WorkDir, Origin: TargetCurrent}
	switch {
	case q.To != "":
		t = Target{Dir: q.To, Origin: TargetFlag}
		if !filepath.IsAbs(t.Dir) {
			t.Dir = filepath.Join(q.WorkDir, t.Dir)
		}
	case q.PackDir != "" && q.Local.Get(q.Side) != "":
		t = Target{Dir: q.Local.Get(q.Side), Origin: TargetRemembered}
	case q.PackDir != "":
		t = Target{Dir: filepath.Join(q.PackDir, "run", string(q.Side)), Origin: TargetRun}
	}
	if !filepath.IsAbs(t.Dir) {
		return t, fail(model.CodeUsage, "Give an absolute folder path", nil, "%q is not an absolute path", t.Dir)
	}
	t.Dir = filepath.Clean(t.Dir)
	if q.PackDir == "" {
		return t, nil
	}
	return t, CheckTarget(t.Dir, q.PackDir, q.Resolver)
}

// CheckTarget refuses the pack folder, any folder that contains it, and folders
// inside files/ or jars/, also when reached through symlinks.
func CheckTarget(target, packDir string, resolve Resolver) error {
	if resolve == nil {
		resolve = ResolvePath
	}
	forms := func(p string) ([]string, error) {
		abs, err := filepath.Abs(p)
		if err != nil {
			return nil, ioFail(err, "cannot resolve %s", p)
		}
		resolved, err := resolve(abs)
		if err != nil {
			return nil, ioFail(err, "cannot resolve %s", p)
		}
		return []string{abs, resolved}, nil
	}
	targets, err := forms(target)
	if err != nil {
		return err
	}
	refuse := func(why string) error {
		return fail(model.CodeUsage, "Choose another folder with --to", nil, "cannot install into %s: %s", target, why)
	}
	packs, err := forms(packDir)
	if err != nil {
		return err
	}
	var sources []string
	for _, name := range []string{"files", "jars"} {
		f, err := forms(filepath.Join(packDir, name))
		if err != nil {
			return err
		}
		sources = append(sources, f...)
	}
	for _, t := range targets {
		for _, pack := range packs {
			if within(t, pack) {
				return refuse("it is or contains the pack folder, which is the source")
			}
		}
		for _, source := range sources {
			if within(source, t) {
				return refuse("it is inside the pack's files/ or jars/")
			}
		}
	}
	return nil
}

// ResolvePath follows the symlinks of the longest existing part of p.
func ResolvePath(p string) (string, error) {
	rest := ""
	for dir := filepath.Clean(p); ; {
		resolved, err := filepath.EvalSymlinks(dir)
		if err == nil {
			return filepath.Join(resolved, rest), nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(dir)
		if info, lerr := os.Lstat(dir); parent == dir || (lerr == nil && info.Mode()&fs.ModeSymlink != 0) {
			return "", err
		}
		rest, dir = filepath.Join(filepath.Base(dir), rest), parent
	}
}

// within reports whether p is dir or below it. Case is ignored: on Linux that
// only refuses more than needed.
func within(dir, p string) bool {
	d := strings.TrimSuffix(model.FoldPath(filepath.ToSlash(filepath.Clean(dir))), "/")
	c := model.FoldPath(filepath.ToSlash(filepath.Clean(p)))
	return c == d || strings.HasPrefix(c, d+"/")
}
