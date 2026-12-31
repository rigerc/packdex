package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/rigerc/packdex/internal/httpx"
	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/resolve"
)

// minecraftListURL is Mojang's list of versions, newest first.
const minecraftListURL = "https://piston-meta.mojang.com/mc/game/version_manifest_v2.json"

// minecraftListLimit bounds the response; the manifest holds every version.
const minecraftListLimit = 16 << 20

// MinecraftVersions lists the Minecraft releases Mojang publishes that a pack
// can use, newest first. An error means "no list"; `init` then asks for a
// version as text instead of offering a pick.
func (d *Deps) MinecraftVersions(ctx context.Context) ([]string, error) {
	url := d.endpoints.Mojang
	if url == "" {
		url = minecraftListURL
	}
	req := httpx.Request{Method: http.MethodGet, URL: url, MaxBytes: minecraftListLimit}
	list, err := httpx.DoJSON[struct {
		Versions []struct {
			ID   string `json:"id"`
			Type string `json:"type"`
		} `json:"versions"`
	}](ctx, d.files, req)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(list.Versions))
	for _, v := range list.Versions {
		// Only what a manifest may hold: exact releases from 1.20.1 on.
		if v.Type != "release" || model.CheckMinecraft(v.ID) != nil {
			continue
		}
		out = append(out, v.ID)
	}
	return out, nil
}

// DefaultMinecraft picks the version that init preselects from the list: the
// newest that the given loader version is for, or that the loader has a release
// for. When that cannot be told it is the newest one.
func (d *Deps) DefaultMinecraft(ctx context.Context, versions []string, loaderName, loaderVersion string) string {
	if len(versions) == 0 {
		return ""
	}
	loaderName = cmp.Or(loaderName, loader.Default)
	// Only NeoForge's versions tell the Minecraft version.
	if loaderVersion != "" && loaderName == model.LoaderNeoForge {
		for _, v := range versions {
			if loader.CheckLine(loaderName, v, loaderVersion) == nil {
				return v
			}
		}
		return versions[0]
	}
	if d.Loader != nil {
		if v, err := d.Loader.NewestWithRelease(ctx, loaderName, versions); err == nil && v != "" {
			return v
		}
	}
	return versions[0]
}

// LoaderVersions lists the loader's releases for the Minecraft version,
// newest first, as `init` offers them to pick from.
func (d *Deps) LoaderVersions(ctx context.Context, loaderName, minecraft string) ([]string, error) {
	return d.Loader.List(ctx, cmp.Or(loaderName, loader.Default), minecraft)
}

// LatestLoader asks for the newest loader of the Minecraft version.
const LatestLoader = "latest"

// VersionsRequest changes the Minecraft or loader version of a pack.
type VersionsRequest struct {
	WorkDir       string
	Minecraft     string // "" keeps it
	LoaderVersion string // "" keeps it, or is LatestLoader for a new Minecraft version
	Check         bool   // write nothing
	DropMissing   bool   // remove entries that have no file
	Force         bool
}

// Why an entry is in the way of new versions.
const (
	BlockedMissing    = "missing"    // no file; DropMissing removes it
	BlockedPinned     = "pinned"     // its pin has no such file
	BlockedDependency = "dependency" // it needs an entry that has no file
)

// Blocked is an entry that is in the way of new versions.
type Blocked struct {
	Key    string `json:"key"`
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
}

// VersionsResult is the data of packdex update with new versions. Changes is
// what happens, or would happen, to the entries that are not in the way.
type VersionsResult struct {
	Check     bool          `json:"check"`
	Minecraft VersionChange `json:"minecraft"`
	// LoaderName is the loader whose version Loader is about.
	LoaderName string        `json:"loader_name"`
	Loader     VersionChange `json:"loader"`
	Changes    []Change      `json:"changes"`
	Blocked    []Blocked     `json:"blocked"`
	Dropped    []string      `json:"dropped"`
}

// UpdateVersions moves the pack to other versions and resolves every entry for
// them. Without DropMissing it is all or nothing.
func (d *Deps) UpdateVersions(ctx context.Context, q VersionsRequest) (VersionsResult, []model.Warning, error) {
	out := VersionsResult{Check: q.Check, LoaderName: "", Minecraft: VersionChange{From: "", To: ""}, Loader: VersionChange{From: "", To: ""}, Changes: []Change{}, Blocked: []Blocked{}, Dropped: []string{}}
	pack, err := d.openFrom(q.WorkDir)
	if err != nil {
		return out, nil, err
	}
	warnings, err := d.setVersions(ctx, pack, q, &out)
	if err != nil {
		return out, warnings, err
	}
	if out.Minecraft.From == out.Minecraft.To && out.Loader.From == out.Loader.To {
		return out, warnings, nil
	}
	before := pack.Lock
	more, err := d.syncAround(ctx, pack, q.Force, &out)
	warnings = append(warnings, more...)
	if err != nil {
		return out, warnings, err
	}
	out.Changes = diffLocks(before, pack.Lock)
	if err := out.blocked(q.DropMissing); err != nil {
		return out, warnings, err
	}
	if q.Check {
		return out, warnings, &model.Error{Code: model.CodeUpdatesFound, Message: "the pack can move to these versions", Hint: "Run the command without --check", Entries: nil, Err: nil}
	}
	return out, warnings, pack.Save()
}

// setVersions edits packdex.toml in memory.
func (d *Deps) setVersions(ctx context.Context, pack *Pack, q VersionsRequest, out *VersionsResult) ([]model.Warning, error) {
	m := pack.Manifest
	minecraft, loaderVersion := m.Minecraft, m.Loader.Version
	if q.Minecraft != "" {
		if err := model.CheckMinecraft(q.Minecraft); err != nil {
			var bad *model.Error
			if errors.As(err, &bad) {
				return nil, usage(bad.Message, bad.Hint)
			}
			return nil, err
		}
		minecraft = q.Minecraft
	}
	var warnings []model.Warning
	if q.LoaderVersion != "" || minecraft != m.Minecraft {
		wanted := q.LoaderVersion
		if wanted == LatestLoader {
			wanted = ""
		}
		chosen, notice, err := d.initLoader(ctx, m.Loader.Name, minecraft, wanted)
		if err != nil {
			return nil, err
		}
		loaderVersion = chosen.Version
		if notice != "" {
			warnings = append(warnings, model.Warning{Code: model.CodeNetwork, Message: notice, Entries: nil})
		}
	}
	out.Minecraft = VersionChange{From: m.Minecraft, To: minecraft}
	out.LoaderName = m.Loader.Name
	out.Loader = VersionChange{From: m.Loader.Version, To: loaderVersion}
	src, err := manifest.SetVersions(pack.Source, minecraft, loaderVersion)
	if err != nil {
		return warnings, err
	}
	return warnings, pack.setSource(src)
}

// syncAround resolves the pack. Each time entries turn out to have no file it
// notes them and goes on without them, so that all are found in one run.
func (d *Deps) syncAround(ctx context.Context, pack *Pack, force bool, out *VersionsResult) ([]model.Warning, error) {
	before := pack.Lock
	for {
		warnings, err := d.Sync(ctx, pack, nil, force)
		var unresolved *resolve.UnresolvedError
		if err == nil || !errors.As(err, &unresolved) {
			return warnings, err
		}
		removed := false
		for _, e := range unresolved.Entries {
			for _, b := range blockers(pack, before, e) {
				_, t, ok := pack.Manifest.Find(b.Key)
				if !ok {
					continue // another missing file already removed it
				}
				if err := pack.deleteEntry(t, b.Key); err != nil {
					return warnings, err
				}
				out.Blocked = append(out.Blocked, b)
				removed = true
			}
		}
		if !removed {
			return warnings, err
		}
	}
}

// blockers names the manifest entries that are in the way because of one
// missing file: the entry itself, or those that need it.
func blockers(pack *Pack, before *lock.Lock, e resolve.NoFile) []Blocked {
	if rule, _, ok := pack.Manifest.Find(e.Key); ok {
		kind := BlockedMissing
		if rule.Pin != "" {
			kind = BlockedPinned
		}
		return []Blocked{{Key: e.Key, Kind: kind, Reason: e.Reason}}
	}
	// A dependency can be needed by another one; go up to what was asked for.
	var out []Blocked
	seen := map[string]bool{}
	next := append([]string{e.Parent}, dependents(before, e.Key)...)
	for len(next) > 0 {
		key := next[0]
		next = next[1:]
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		if _, _, ok := pack.Manifest.Find(key); ok {
			out = append(out, Blocked{Key: key, Kind: BlockedDependency, Reason: "needs " + e.Reason})
			continue
		}
		next = append(next, dependents(before, key)...)
	}
	return out
}

// blocked moves what may go to Dropped and fails for the rest.
func (r *VersionsResult) blocked(drop bool) error {
	slices.SortFunc(r.Blocked, func(a, b Blocked) int { return strings.Compare(a.Key, b.Key) })
	var left []Blocked
	var lines []string
	pinned := false
	for _, b := range r.Blocked {
		if drop && b.Kind == BlockedMissing {
			r.Dropped = append(r.Dropped, b.Key)
			continue
		}
		pinned = pinned || b.Kind == BlockedPinned
		left = append(left, b)
		reason := b.Reason
		if b.Kind == BlockedDependency {
			reason = b.Key + " " + reason
		}
		lines = append(lines, reason)
	}
	if len(left) == 0 {
		r.Blocked = []Blocked{}
		return nil
	}
	r.Blocked = left
	hint := "Nothing was changed. --drop-missing removes entries without a file"
	if drop {
		hint = "Nothing was changed. --drop-missing does not remove pinned entries, or entries that need a missing one; do that with packdex rm"
	}
	if pinned {
		hint += ". Release a pin with packdex pin <key> --remove"
	}
	return &model.Error{
		Code:    model.CodeNoVersion,
		Message: fmt.Sprintf("cannot move to Minecraft %s with %s %s; entries in the way: %d", r.Minecraft.To, loader.Display(r.LoaderName), r.Loader.To, len(left)),
		Hint:    hint, Entries: lines, Err: nil,
	}
}
