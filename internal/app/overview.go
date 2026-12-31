package app

import (
	"slices"

	"github.com/rigerc/packdex/internal/install"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/model"
)

// OverviewResult is the local state of a pack for the desktop "All packs" screen.
type OverviewResult struct {
	Dir       string       `json:"dir"`
	Name      string       `json:"name"`
	Version   string       `json:"version"`
	Summary   string       `json:"summary,omitempty"`
	Minecraft string       `json:"minecraft"`
	Loader    model.Loader `json:"loader"`
	// Counts are the number of entries in the manifest.
	Mods          int `json:"mods"`
	ResourcePacks int `json:"resourcepacks"`
	Shaders       int `json:"shaders"`
	// Lock reports the lock state.
	HasLock bool `json:"has_lock"`
	Stale   bool `json:"stale"`
	// StaleEntries lists changed/added/removed keys when the lock is stale.
	StaleEntries []string `json:"stale_entries,omitempty"`
	// Launcher is the linked launcher instance, if any.
	Launcher *OverviewLauncher `json:"launcher,omitempty"`
}

// OverviewLauncher is the linked launcher instance reported by Overview.
type OverviewLauncher struct {
	Name     string `json:"name"`
	Instance string `json:"instance"`
	Managed  bool   `json:"managed"`
}

// Overview reads the pack around dir and reports its state. It makes no
// network requests and does not resolve or download anything.
func (d *Deps) Overview(dir string) (OverviewResult, error) {
	root, err := d.findPack(dir)
	if err != nil {
		return OverviewResult{}, err
	}
	p, err := OpenPack(root)
	if err != nil {
		return OverviewResult{}, err
	}
	local, err := install.ReadLocal(p.Dir)
	if err != nil {
		return OverviewResult{}, err
	}

	stale := lock.Compare(p.Lock, p.Manifest)
	out := OverviewResult{
		Dir:           p.Dir,
		Name:          p.Manifest.Name,
		Version:       p.Manifest.Version,
		Summary:       p.Manifest.Summary,
		Minecraft:     p.Manifest.Minecraft,
		Loader:        p.Manifest.Loader,
		Mods:          len(p.Manifest.Mods),
		ResourcePacks: len(p.Manifest.ResourcePacks),
		Shaders:       len(p.Manifest.Shaders),
		HasLock:       p.HasLock,
		Stale:         stale.Stale(),
		StaleEntries:  nil,
		Launcher:      nil,
	}
	if out.Stale {
		entries := make([]string, 0, len(stale.Added)+len(stale.Removed)+len(stale.Changed))
		entries = append(entries, stale.Added...)
		entries = append(entries, stale.Removed...)
		entries = append(entries, stale.Changed...)
		if len(entries) > 0 {
			slices.Sort(entries)
			out.StaleEntries = entries
		}
	}
	if local.Launcher != nil {
		out.Launcher = &OverviewLauncher{
			Name:     local.Launcher.Name,
			Instance: local.Launcher.Instance,
			Managed:  local.Launcher.Managed,
		}
	}
	return out, nil
}
