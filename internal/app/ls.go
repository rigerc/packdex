package app

import (
	"maps"
	"slices"

	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
)

// ListRequest filters ls. Empty Side and Type do not filter.
type ListRequest struct {
	WorkDir string
	Side    model.Side // client or server
	Type    model.Type
}

// ListEntry is one row of ls.
type ListEntry struct {
	Key          string        `json:"key"`
	Type         model.Type    `json:"type"`
	Name         string        `json:"name,omitempty"`
	Version      string        `json:"version,omitempty"`
	Side         model.Side    `json:"side,omitempty"`
	Source       model.Source  `json:"source,omitempty"`
	Pairing      model.Pairing `json:"pairing,omitempty"`
	ModrinthID   string        `json:"modrinth_id,omitempty"`
	CurseForgeID string        `json:"curseforge_id,omitempty"`
	// Dependency marks an entry that is only there because others need it.
	Dependency bool `json:"dependency"`
	// Minecraft is set when the file is for another version than the pack.
	Minecraft string `json:"minecraft,omitempty"`
	Optional  bool   `json:"optional"`
	// Pin is the version, file or tag that the entry is held at.
	Pin string `json:"pin,omitempty"`
	// Channel is the release channel the entry asks for, when it names one.
	Channel model.Channel `json:"channel,omitempty"`
	// Locked is false for a manifest entry the lock does not have yet.
	Locked bool `json:"locked"`
}

// ListResult is the content of a pack.
type ListResult struct {
	Entries []ListEntry `json:"entries"`
}

// List reads the entries of the pack. A stale lock is listed with a warning.
func (d *Deps) List(q ListRequest) (ListResult, []model.Warning, error) {
	res := ListResult{Entries: []ListEntry{}}
	if q.Side != "" && q.Side != model.SideClient && q.Side != model.SideServer {
		return res, nil, usage("--side must be client or server", "")
	}
	if q.Type != "" && !slices.Contains(model.Types(), q.Type) {
		return res, nil, usage("--type must be mod, resourcepack or shader", "")
	}
	p, err := d.openFrom(q.WorkDir)
	if err != nil {
		return res, nil, err
	}
	var warnings []model.Warning
	if s := lock.Compare(p.Lock, p.Manifest); s.Stale() {
		warnings = append(warnings, model.Warning{
			Code: model.CodeLockStale, Message: "packdex.lock does not match packdex.toml; run packdex install",
			Entries: slices.Concat(s.Added, s.Removed, s.Changed),
		})
	}
	rows := map[string]ListEntry{}
	for key, e := range p.Lock.Entries {
		rule, _, _ := p.Manifest.Find(key)
		rows[key] = ListEntry{
			Key: key, Type: e.Type, Name: e.Name, Version: e.Version, Side: e.EffectiveSide(p.Manifest, key),
			Source: e.Source, Pairing: e.Pairing, ModrinthID: listModrinthID(e, rule), CurseForgeID: listCurseForgeID(e, rule),
			Dependency: e.Request == nil, Minecraft: e.Minecraft, Optional: rule.Optional,
			Pin: pinOf(rule), Channel: rule.Channel, Locked: true,
		}
	}
	for _, t := range model.Types() {
		for key, rule := range p.Manifest.Table(t) {
			if _, ok := rows[key]; !ok {
				rows[key] = ListEntry{
					Key: key, Type: t, Name: "", Version: "", Side: rule.Side, Source: rule.Source, Pairing: "",
					ModrinthID: rule.Modrinth, CurseForgeID: rule.CurseForge,
					Dependency: false, Minecraft: "", Optional: rule.Optional, Pin: pinOf(rule), Channel: rule.Channel, Locked: false,
				}
			}
		}
	}
	for _, key := range slices.Sorted(maps.Keys(rows)) {
		row := rows[key]
		// The side of an unlocked entry without an override is not known yet.
		if q.Side != "" && row.Side != "" && !row.Side.On(q.Side) || q.Type != "" && row.Type != q.Type {
			continue
		}
		res.Entries = append(res.Entries, row)
	}
	return res, warnings, nil
}

// pinOf is what holds a manifest entry at one version.
func pinOf(rule manifest.Entry) string {
	if rule.Pin != "" {
		return rule.Pin
	}
	return rule.Tag
}

func listModrinthID(e lock.Entry, rule manifest.Entry) string {
	if f, ok := e.Files[model.Modrinth]; ok && f.ProjectID != "" {
		return f.ProjectID
	}
	return rule.Modrinth
}

func listCurseForgeID(e lock.Entry, rule manifest.Entry) string {
	if f, ok := e.Files[model.CurseForge]; ok && f.ProjectID != "" {
		return f.ProjectID
	}
	return rule.CurseForge
}
