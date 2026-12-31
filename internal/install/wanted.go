package install

import (
	"cmp"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
)

// Wanted is everything one side of a pack puts into a game folder.
type Wanted struct {
	Side      model.Side
	Name      string
	Version   string
	Minecraft string
	Loader    model.Loader
	Files     map[string]WantedFile // keyed by game folder path
	// Overwrite replaces files the user edited instead of keeping them.
	Overwrite bool
}

// WantedFile is one file to install.
type WantedFile struct {
	SHA512 string
	Size   int64
	From   From
	Ref    model.FileRef // the download, when From.Entry is set
	Local  string        // absolute source path, when From.File is set
	Exec   bool          // the source under files/ is executable
}

// BuildWanted combines the lock, the manifest and files/ for one side.
func BuildWanted(packDir string, l *lock.Lock, m *manifest.Manifest, side model.Side) (Wanted, error) {
	w := Wanted{
		Side: side, Name: m.Name, Version: m.Version, Minecraft: l.Minecraft, Loader: l.Loader,
		Files: map[string]WantedFile{}, Overwrite: false,
	}
	if side != model.SideClient && side != model.SideServer {
		return w, fail(model.CodeUsage, "Use --side client or --side server", nil, "%q is not a side", side)
	}
	taken := map[string]string{} // folded path to the thing that installs it
	for _, key := range slices.Sorted(maps.Keys(l.Entries)) {
		e := l.Entries[key]
		me, _, _ := m.Find(key)
		if !e.EffectiveSide(m, key).On(side) || !me.StartsOn() {
			continue
		}
		ref := e.File()
		if err := model.CheckFilename(ref.Filename); err != nil {
			return w, err
		}
		p := e.Path()
		if err := checkPath(p); err != nil {
			return w, err
		}
		if !sha512Pattern.MatchString(ref.Hashes.SHA512) {
			return w, fail(model.CodeLockInvalid, "Run packdex update "+key, nil, "%s has no sha512 in the lock", key)
		}
		if other, ok := taken[model.FoldPath(p)]; ok {
			return w, fail(model.CodeConflict, "Remove one of them", nil, "%s and %s both install %s", other, key, p)
		}
		taken[model.FoldPath(p)] = key
		w.Files[p] = WantedFile{
			SHA512: ref.Hashes.SHA512, Size: ref.Size, From: From{Entry: key, File: ""},
			Ref: ref, Local: "", Exec: false,
		}
	}
	files, err := packFiles(packDir, side)
	if err != nil {
		return w, err
	}
	for _, fold := range slices.Sorted(maps.Keys(files)) {
		f := files[fold]
		if key, ok := taken[fold]; ok {
			return w, fail(model.CodeConflict, "Remove the file from files/ or the entry from the pack", nil,
				"%s is also installed by %s", f.from, key)
		}
		sum, size, err := hashFile(f.local)
		if err != nil {
			return w, ioFail(err, "cannot read %s", f.from)
		}
		w.Files[f.path] = WantedFile{
			SHA512: sum, Size: size, From: From{Entry: "", File: f.from},
			Ref: model.FileRef{}, Local: f.local, Exec: f.exec,
		}
	}
	return w, checkNesting(w.Files)
}

// checkNesting refuses a path that is both a file and a folder.
func checkNesting(files map[string]WantedFile) error {
	folded := map[string]bool{}
	for p := range files {
		folded[model.FoldPath(p)] = true
	}
	for _, p := range slices.Sorted(maps.Keys(files)) {
		for dir := path.Dir(p); dir != "."; dir = path.Dir(dir) {
			if folded[model.FoldPath(dir)] {
				return fail(model.CodeConflict, "Rename one of them", nil, "%s is both a file and a folder", dir)
			}
		}
	}
	return nil
}

type packFile struct {
	path  string // game folder path
	from  string // pack path, files/<side>/...
	local string
	exec  bool
}

var ignoredNames = map[string]bool{".DS_Store": true, "Thumbs.db": true, ".gitkeep": true}

// packFiles reads files/common and files/<side>, keyed by folded game path. A
// side file replaces the common one.
func packFiles(packDir string, side model.Side) (map[string]packFile, error) {
	out := map[string]packFile{}
	for _, layer := range []string{"files", "files/common", "files/" + string(side)} {
		root := filepath.Join(packDir, filepath.FromSlash(layer))
		info, err := os.Lstat(root)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, ioFail(err, "cannot read %s", layer)
		}
		if !info.IsDir() {
			return nil, fail(model.CodeUnsafePath, "Symlinks are not allowed in files/", nil, "%s is not a folder", layer)
		}
		if layer == "files" {
			continue
		}
		if err := addLayer(out, root, layer); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// SidedFile is a file in files/ and the side it is installed on.
type SidedFile struct {
	Path  string // in the game folder
	Side  model.Side
	Local string // where it is now
}

// PackFiles lists the files in files/ for both sides, sorted by path. A path is
// there twice if the sides get different files. It refuses what an install would
// refuse.
func PackFiles(packDir string) ([]SidedFile, error) {
	client, err := packFiles(packDir, model.SideClient)
	if err != nil {
		return nil, err
	}
	server, err := packFiles(packDir, model.SideServer)
	if err != nil {
		return nil, err
	}
	var out []SidedFile
	for fold, f := range client {
		side := model.SideClient
		if other, ok := server[fold]; ok {
			same, err := sameContent(f, other)
			if err != nil {
				return nil, err
			}
			if same {
				// The sides may spell a path differently. The client's spelling wins.
				side = model.SideBoth
				delete(server, fold)
			}
		}
		out = append(out, SidedFile{Path: f.path, Side: side, Local: f.local})
	}
	for _, f := range server {
		out = append(out, SidedFile{Path: f.path, Side: model.SideServer, Local: f.local})
	}
	slices.SortFunc(out, func(a, b SidedFile) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Side, b.Side))
	})
	return out, nil
}

func sameContent(a, b packFile) (bool, error) {
	if a.local == b.local {
		return true, nil
	}
	first, _, err := hashFile(a.local)
	if err != nil {
		return false, ioFail(err, "cannot read %s", a.from)
	}
	second, _, err := hashFile(b.local)
	if err != nil {
		return false, ioFail(err, "cannot read %s", b.from)
	}
	return first == second, nil
}

// SideFiles gives the size of each file in files/ that one side installs, by game
// folder path.
func SideFiles(packDir string, side model.Side) (map[string]int64, error) {
	files, err := packFiles(packDir, side)
	if err != nil {
		return nil, err
	}
	sizes := make(map[string]int64, len(files))
	for _, f := range files {
		info, err := os.Lstat(f.local)
		if err != nil {
			return nil, ioFail(err, "cannot read %s", f.from)
		}
		sizes[f.path] = info.Size()
	}
	return sizes, nil
}

func addLayer(out map[string]packFile, root, layer string) error {
	seen := map[string]bool{}
	err := filepath.WalkDir(root, func(full string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, full)
		if err != nil {
			return err
		}
		from := layer + "/" + filepath.ToSlash(rel)
		if d.Type()&fs.ModeSymlink != 0 {
			return fail(model.CodeUnsafePath, "Replace the link with a copy of the file", nil, "%s is a symlink", from)
		}
		if d.IsDir() || ignoredNames[d.Name()] {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fail(model.CodeUnsafePath, "", nil, "%s is not a regular file", from)
		}
		p := filepath.ToSlash(rel)
		if err := checkPath(p); err != nil {
			return err
		}
		fold := model.FoldPath(p)
		if seen[fold] {
			return fail(model.CodeConflict, "Rename one of them", nil, "%s differs from another file only in case", from)
		}
		seen[fold] = true
		out[fold] = packFile{path: p, from: from, local: full, exec: info.Mode()&0o111 != 0}
		return nil
	})
	var known *model.Error
	if err != nil && !errors.As(err, &known) {
		return ioFail(err, "cannot read %s", strings.TrimSuffix(layer, "/"))
	}
	return err
}
