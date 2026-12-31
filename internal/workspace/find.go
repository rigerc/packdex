package workspace

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/rigerc/packdex/internal/manifest"
)

// PacksFolder holds the packs of a workspace, one folder each.
const PacksFolder = "packs"

// Find looks for the workspace that dir is in: the nearest folder with packs in
// its packs folder, from dir up to the root of the Git repository. Outside a
// repository only dir itself counts, so that an unrelated packs folder further up
// is never used. It returns no names when there is no such folder.
func Find(dir string) (root string, names []string) {
	last := GitRoot(dir)
	if last == "" {
		last = dir
	}
	for cur := dir; ; cur = filepath.Dir(cur) {
		if names := Packs(cur); len(names) > 0 {
			return cur, names
		}
		if cur == last || filepath.Dir(cur) == cur {
			return "", nil
		}
	}
}

// Packs lists the folder names of the packs directly under packs/ in root,
// sorted. Symlinks are left out, as the scripts of the template do. A folder that
// cannot be read has no packs.
func Packs(root string) []string {
	folder := filepath.Join(root, PacksFolder)
	if info, err := os.Lstat(folder); err != nil || !info.IsDir() {
		return nil
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if info, err := os.Lstat(filepath.Join(folder, e.Name(), manifest.Filename)); err == nil && info.Mode().IsRegular() {
			names = append(names, e.Name())
		}
	}
	return names
}

// GitRoot returns the nearest folder from dir upwards that holds .git, or "".
func GitRoot(dir string) string {
	for cur := dir; ; cur = filepath.Dir(cur) {
		if _, err := os.Lstat(filepath.Join(cur, ".git")); err == nil {
			return cur
		} else if !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, fs.ErrInvalid) {
			return "" // unreadable or odd
		}
		if filepath.Dir(cur) == cur {
			return ""
		}
	}
}
