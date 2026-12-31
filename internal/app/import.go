package app

import (
	"context"

	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/pkgio"
)

// ImportRequest names what to import and where to put it.
type ImportRequest struct {
	WorkDir  string
	Source   string // packdex archive, .mrpack, CurseForge zip, or packwiz folder or zip
	To       string // default: a new folder in WorkDir named after the pack
	Progress Progress
}

// ImportResult describes the new pack.
type ImportResult struct {
	Dir           string `json:"dir"`
	Name          string `json:"name"`
	Version       string `json:"version"`
	Minecraft     string `json:"minecraft"`
	LoaderVersion string `json:"loader_version"`
	Mods          int    `json:"mods"`
	ResourcePacks int    `json:"resourcepacks"`
	Shaders       int    `json:"shaders"`
	Files         int    `json:"files"`
	// Unlocked entries wait for a CurseForge API key.
	Unlocked []string `json:"not_locked"`
	// NeedsKey entries can only be installed with a CurseForge API key, and
	// Manual ones have to be downloaded by hand.
	NeedsKey []string `json:"needs_key,omitempty"`
	Manual   []string `json:"manual,omitempty"`
}

// Import turns another pack format into a new pack folder.
func (d *Deps) Import(ctx context.Context, q ImportRequest) (ImportResult, []model.Warning, error) {
	var res ImportResult
	q.Progress.say(StageRead, "reading %s", q.Source)
	im, err := pkgio.Import(ctx, absFrom(q.WorkDir, q.Source), pkgio.ImportOptions{
		Modrinth:   d.Platforms[model.Modrinth],
		CurseForge: d.Platforms[model.CurseForge], // nil without a key
		Fetcher:    reportingFetcher{inner: d.Fetcher(""), progress: q.Progress},
		TempDir:    "",
		Limits:     pkgio.Limits{Files: 0, TotalSize: 0, Ratio: 0},
	})
	if err != nil {
		return res, nil, err
	}
	defer func() { _ = im.Close() }()

	m := im.Manifest
	dir := q.To
	if dir == "" {
		if dir, err = model.KeyFromSlug(m.Name, func(string) bool { return false }); err != nil {
			dir = "pack"
		}
	}
	dir = absFrom(q.WorkDir, dir)
	if err := im.Write(dir); err != nil {
		return res, im.Warnings, err
	}
	res = ImportResult{
		Dir: dir, Name: m.Name, Version: m.Version, Minecraft: m.Minecraft, LoaderVersion: m.Loader.Version,
		Mods: len(m.Mods), ResourcePacks: len(m.ResourcePacks), Shaders: len(m.Shaders), Files: len(im.Files),
		Unlocked: append([]string{}, im.Unlocked...), NeedsKey: nil, Manual: nil,
	}
	res.NeedsKey, res.Manual = pkgio.NeedsKey(im.Lock)
	return res, im.Warnings, scaffold(dir)
}
