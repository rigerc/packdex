// Package library stores known pack roots and loads library data for the desktop app.
package library

import (
	"os"
	"path/filepath"
	"sort"

	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/workspace"
)

// FoundPack is a pack directory discovered from a root.
type FoundPack struct {
	Dir  string // absolute pack directory
	Root string // absolute root that produced it
}

// IsPackDir reports whether dir contains a packdex.toml file.
func IsPackDir(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, manifest.Filename))
	return err == nil && !info.IsDir()
}

// Discover finds packs under roots. A root that is a pack is returned as-is.
// A root that is a workspace (has packs/) returns its packs. Otherwise
// immediate child directories containing packdex.toml are returned. Results are
// deduplicated by absolute pack dir.
func Discover(roots []string) []FoundPack {
	seen := map[string]bool{}
	var out []FoundPack
	for _, root := range roots {
		root = cleanAbs(root)
		if root == "" {
			continue
		}
		for _, p := range discoverRoot(root) {
			if seen[p.Dir] {
				continue
			}
			seen[p.Dir] = true
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Dir == out[j].Dir {
			return out[i].Root < out[j].Root
		}
		return out[i].Dir < out[j].Dir
	})
	return out
}

func discoverRoot(root string) []FoundPack {
	if IsPackDir(root) {
		return []FoundPack{{Dir: root, Root: root}}
	}
	if names := workspace.Packs(root); len(names) > 0 {
		out := make([]FoundPack, 0, len(names))
		for _, name := range names {
			out = append(out, FoundPack{
				Dir:  filepath.Join(root, workspace.PacksFolder, name),
				Root: root,
			})
		}
		return out
	}
	// A plain folder containing pack folders: scan one level.
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []FoundPack
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(root, e.Name())
		if IsPackDir(dir) {
			out = append(out, FoundPack{Dir: dir, Root: root})
		}
	}
	return out
}

func cleanAbs(path string) string {
	if path == "" {
		return ""
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	return filepath.Clean(abs)
}

// RootsForDir returns watch roots for a library root. It includes the root
// itself and, when present, its packs/ directory so new packs show up.
func RootsForDir(root string) []string {
	root = cleanAbs(root)
	out := []string{root}
	packs := filepath.Join(root, workspace.PacksFolder)
	if info, err := os.Stat(packs); err == nil && info.IsDir() {
		out = append(out, packs)
	}
	return out
}
