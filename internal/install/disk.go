package install

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rigerc/packdex/internal/model"
)

// Disk is what the game folder holds at the paths of interest, keyed by
// model.FoldPath so that all systems treat case alike.
type Disk map[string]DiskFile

// DiskFile is one existing thing at a path.
type DiskFile struct {
	Name   string // the path as spelled on disk
	SHA512 string
	Size   int64
	// Irregular marks a symlink, folder or special file.
	Irregular bool
}

type scanner struct {
	root string
	dirs map[string][]fs.DirEntry
}

// ScanDisk looks up each path, matching names without regard to case. Missing
// paths are left out. A link that leaves the folder is an error.
func ScanDisk(gameDir string, paths []string) (Disk, error) {
	s := scanner{root: gameDir, dirs: map[string][]fs.DirEntry{}}
	disk := Disk{}
	for _, p := range paths {
		if err := checkPath(p); err != nil {
			return nil, err
		}
		actual, ok, err := s.find(p)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		f, err := inspect(gameDir, actual)
		if err != nil {
			return nil, err
		}
		disk[model.FoldPath(p)] = f
	}
	return disk, nil
}

func inspect(gameDir, rel string) (DiskFile, error) {
	f := DiskFile{Name: rel, SHA512: "", Size: 0, Irregular: true}
	dir := path.Dir(rel)
	if dir != "." {
		if _, err := model.SafeJoin(gameDir, dir); err != nil {
			return f, err
		}
	}
	full := filepath.Join(gameDir, filepath.FromSlash(rel))
	info, err := os.Lstat(full)
	if err != nil {
		return f, ioFail(err, "cannot inspect %s", rel)
	}
	if !info.Mode().IsRegular() {
		return f, nil
	}
	f.SHA512, f.Size, err = hashFile(full)
	if err != nil {
		return f, ioFail(err, "cannot read %s", rel)
	}
	f.Irregular = false
	return f, nil
}

// find resolves p one segment at a time and returns the spelling on disk.
func (s *scanner) find(p string) (string, bool, error) {
	actual := ""
	segments := strings.Split(p, "/")
	for i, segment := range segments {
		entries, err := s.list(actual)
		if err != nil {
			return "", false, err
		}
		at := slices.IndexFunc(entries, func(e fs.DirEntry) bool { return e.Name() == segment })
		if at < 0 {
			fold := model.FoldPath(segment)
			at = slices.IndexFunc(entries, func(e fs.DirEntry) bool { return model.FoldPath(e.Name()) == fold })
		}
		if at < 0 {
			return "", false, nil
		}
		entry := entries[at]
		actual = path.Join(actual, entry.Name())
		// A file where a folder should be holds nothing below it.
		if i < len(segments)-1 && !entry.IsDir() && entry.Type()&fs.ModeSymlink == 0 {
			return "", false, nil
		}
	}
	return actual, true, nil
}

func (s *scanner) list(rel string) ([]fs.DirEntry, error) {
	if entries, ok := s.dirs[rel]; ok {
		return entries, nil
	}
	full := s.root
	if rel != "" {
		var err error
		if full, err = model.SafeJoin(s.root, rel); err != nil {
			return nil, err
		}
		if info, err := os.Stat(full); err == nil && !info.IsDir() {
			return nil, nil
		}
	}
	entries, err := os.ReadDir(full)
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	if err != nil {
		return nil, ioFail(err, "cannot list %s", full)
	}
	s.dirs[rel] = entries
	return entries, nil
}
