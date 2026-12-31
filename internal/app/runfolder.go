package app

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"

	"github.com/rigerc/packdex/internal/install"
	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
)

const (
	// checkMarker says that packdex owns a check folder, also while it is empty
	// but for the loader's libraries.
	checkMarker = "check"
	metaName    = ".packdex"
	lockFile    = "lock"
)

// serverFolder chooses the folder of the server and refuses an unsafe one
// without changing anything.
func serverFolder(packDir string, check bool) (string, error) {
	local, err := install.ReadLocal(packDir)
	if err != nil {
		return "", err
	}
	query := install.TargetQuery{
		Side: model.SideServer, To: "", PackDir: packDir, Local: local, WorkDir: packDir, Resolver: nil,
	}
	if check {
		if err := install.RefuseLinks(packDir, "run", "check"); err != nil {
			return "", err
		}
		query.To = filepath.Join(packDir, "run", "check")
	}
	target, err := install.SelectTarget(query)
	if err != nil || !check {
		return target.Dir, err
	}
	refuse := func(why string) (string, error) {
		return "", &model.Error{
			Code: model.CodeConflict, Message: "run server --check empties " + target.Dir + ", but " + why,
			Hint: "Move that folder away", Entries: nil, Err: nil,
		}
	}
	if info, err := os.Stat(target.Dir); err == nil {
		for _, remembered := range []string{local.Client, local.Server} {
			if other, err := os.Stat(remembered); err == nil && os.SameFile(info, other) {
				return refuse("local.toml remembers it as a game folder")
			}
		}
	}
	owned, err := ownedCheckFolder(target.Dir)
	if err != nil {
		return "", err
	}
	if !owned {
		return refuse("packdex did not install into it")
	}
	return target.Dir, nil
}

// ownedCheckFolder reports whether dir may be emptied: packdex installed into
// it, or there is nothing in it.
func ownedCheckFolder(dir string) (bool, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, ioError("cannot read "+dir, err)
	}
	if len(entries) == 0 {
		return true, nil
	}
	meta := filepath.Join(dir, metaName)
	info, err := os.Lstat(meta)
	if err != nil || !info.IsDir() {
		return false, nil //nolint:nilerr // without the folder packdex was never here
	}
	for _, name := range []string{"state.json", checkMarker} {
		if info, err := os.Lstat(filepath.Join(meta, name)); err == nil && info.Mode().IsRegular() {
			return true, nil
		}
	}
	// An earlier run that only got as far as taking the lock.
	inside, err := os.ReadDir(meta)
	if err != nil {
		return false, ioError("cannot read "+meta, err)
	}
	only := func(e fs.DirEntry) bool { return e.Name() != lockFile }
	return len(entries) == 1 && !slices.ContainsFunc(inside, only), nil
}

// serverFiles names what a loader's server installation puts in the server folder
// itself. The installer replaces what is of another version.
func serverFiles(m *manifest.Manifest) []string {
	installer, err := loader.Server(m.Loader.Name)
	if err != nil {
		return nil
	}
	spec, ok := installer.ServerInstall(m.Minecraft, m.Loader.Version, runtime.GOOS)
	if !ok {
		return nil
	}
	return []string{spec.LaunchFile, spec.Extra}
}

// emptyCheckFolder removes everything but libraries/, the files named in kept and
// the held lock. All
// removals go through os.Root, so a link inside is removed and not followed.
func emptyCheckFolder(dir string, kept []string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return ioError("cannot open "+dir, err)
	}
	defer func() { _ = root.Close() }()
	// First, so that an interrupted run still finds its own folder.
	if err := root.WriteFile(metaName+"/"+checkMarker, nil, 0o644); err != nil {
		return ioError("cannot write in "+dir, err)
	}
	empty := func(folder string, keep func(fs.DirEntry) bool) error {
		entries, err := fs.ReadDir(root.FS(), folder)
		if err != nil {
			return ioError("cannot read "+dir, err)
		}
		for _, e := range entries {
			if keep(e) {
				continue
			}
			name := e.Name()
			if folder != "." {
				name = folder + "/" + name
			}
			if err := root.RemoveAll(name); err != nil {
				return ioError("cannot empty "+dir, err)
			}
		}
		return nil
	}
	if err := empty(".", func(e fs.DirEntry) bool {
		return e.Name() == metaName || e.Name() == "libraries" && e.IsDir() || e.Type().IsRegular() && slices.Contains(kept, e.Name())
	}); err != nil {
		return err
	}
	return empty(metaName, func(e fs.DirEntry) bool { return e.Name() == lockFile || e.Name() == checkMarker })
}
