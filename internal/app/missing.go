package app

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/resolve"
)

// Limits of add --missing. Every candidate costs a resolution and a download,
// so only the first few hits of a search are tried.
const (
	missingHits   = 6  // search hits tried for one mod ID
	missingRounds = 10 // providers added in one run; each can need more
)

// MissingMod is a mod that jars need and nothing in the pack has.
type MissingMod struct {
	Mod      string   `json:"mod"`
	NeededBy []string `json:"needed_by"`
	// Candidates are the projects that were tried and do provide the mod, in
	// the order of the search. Set when add --missing could not choose one.
	Candidates []Provider `json:"candidates"`
}

// Provider is a project whose file was resolved and read, and which brings the
// mod that was asked for in a version that the requirements accept.
type Provider struct {
	Ref     string       `json:"ref"`
	Name    string       `json:"name"`
	Slug    string       `json:"slug"`
	Source  model.Source `json:"source"`
	Version string       `json:"version"`
}

// AddMissing looks for the projects that provide the mods which jars of the
// pack need and the pack lacks (mod_missing). A project counts only after its
// file was resolved and read: it must bring the mod in a version that every
// requirement accepts. Exactly one such project, or the one that o.Choose
// picks, is added; otherwise the candidates are listed and nothing is added.
// With o.DryRun nothing is written and the first round is only reported.
func (d *Deps) AddMissing(ctx context.Context, dir string, o AddOptions) (AddResult, []model.Warning, error) {
	out := AddResult{Entries: []Added{}, Changes: []Change{}, Optional: []Suggestion{}, Missing: []MissingMod{}, DryRun: o.DryRun}
	if len(o.Refs) > 0 || o.Pin != "" || o.Tag != "" || o.Asset != "" || o.Source != "" || o.Type != "" || o.Side != "" || o.Optional {
		return out, nil, usage("--missing takes no projects and no per-project options", "Use --channel and --force, or add a project by name")
	}
	pack, err := d.openFrom(dir)
	if err != nil {
		return out, nil, err
	}
	before := pack.Lock
	var warnings []model.Warning
	found := map[string][]Provider{}
	tried := map[string]bool{}
	for round := 0; round < missingRounds; round++ {
		if round > 0 {
			if pack, err = d.openFrom(dir); err != nil {
				return out, warnings, err
			}
		}
		added := false
		for _, mod := range slices.Sorted(maps.Keys(d.missingMods(ctx, pack))) {
			if tried[mod] {
				continue
			}
			tried[mod] = true
			candidates := d.providers(ctx, dir, pack, mod, o)
			found[mod] = candidates
			pick, err := pickProvider(mod, candidates, o)
			if err != nil {
				return out, warnings, err
			}
			if pick == nil || o.DryRun {
				continue
			}
			res, w, err := d.Add(ctx, dir, AddOptions{Refs: []string{pick.Ref}, Channel: o.Channel, Force: o.Force})
			warnings = append(warnings, w...)
			if err != nil {
				return out, warnings, err
			}
			out.Entries = append(out.Entries, res.Entries...)
			out.Optional = append(out.Optional, res.Optional...)
			added = true
			break // what was added may bring or need more
		}
		if !added {
			break
		}
	}
	if pack, err = d.openFrom(dir); err != nil {
		return out, warnings, err
	}
	out.Changes = diffLocks(before, pack.Lock)
	for mod, needed := range d.missingMods(ctx, pack) {
		out.Missing = append(out.Missing, MissingMod{Mod: mod, NeededBy: needed, Candidates: found[mod]})
	}
	slices.SortFunc(out.Missing, func(a, b MissingMod) int { return strings.Compare(a.Mod, b.Mod) })
	return out, warnings, nil
}

// pickProvider chooses the project to add: the only candidate, or the one the
// caller picks. nil means none was chosen and the candidates are only listed.
func pickProvider(mod string, candidates []Provider, o AddOptions) (*Provider, error) {
	switch {
	case len(candidates) == 0:
		return nil, nil
	case len(candidates) == 1:
		return &candidates[0], nil
	case o.Choose == nil || o.DryRun:
		return nil, nil
	}
	names := make([]string, len(candidates))
	for i, c := range candidates {
		names[i] = c.Slug
	}
	chosen, err := o.Choose(mod, names)
	if err != nil {
		return nil, err
	}
	for i, c := range candidates {
		if c.Slug == chosen {
			return &candidates[i], nil
		}
	}
	return nil, nil
}

// modProblems checks the jars of the pack as they are in the cache now, which
// is also right for a lock that an older packdex read wrongly.
func (d *Deps) modProblems(ctx context.Context, p *Pack) []resolve.ModProblem {
	read := copyEntries(p.Lock)
	readCached(ctx, d.Fetcher(p.Dir), read)
	return resolve.CheckMods(read, p.Manifest, shipsJars(p.Dir) || len(resolve.Unlocked(p.Lock, p.Manifest)) > 0)
}

// missingMods maps each mod ID that jars of the pack need, and nothing in it
// has, to the entries that need it.
func (d *Deps) missingMods(ctx context.Context, p *Pack) map[string][]string {
	out := map[string][]string{}
	for _, m := range d.modProblems(ctx, p) {
		if m.Code == resolve.WarnModMissing && !slices.Contains(out[m.Mod], m.Key) {
			out[m.Mod] = append(out[m.Mod], m.Key)
		}
	}
	for _, needed := range out {
		slices.Sort(needed)
	}
	return out
}

// providers searches for mod and keeps the projects that bring it: each is
// added to a copy of the pack, whose jar is read, and kept when nothing is
// missing of the mod afterwards. A project that cannot be resolved for this
// pack is left out.
func (d *Deps) providers(ctx context.Context, dir string, pack *Pack, mod string, o AddOptions) []Provider {
	res, err := d.Search(ctx, dir, SearchOptions{Query: mod, Limit: missingHits})
	if err != nil {
		return nil
	}
	var out []Provider
	for _, hit := range res.Hits {
		if ctx.Err() != nil {
			break
		}
		ref := "mr:" + hit.ModrinthID
		if hit.ModrinthID == "" {
			ref = "cf:" + hit.CurseForgeID
		}
		if hit.ModrinthID == "" && hit.CurseForgeID == "" || inPack(pack, hit) {
			continue
		}
		var after *Pack
		_, _, err := d.Add(ctx, dir, AddOptions{
			Refs: []string{ref}, Channel: o.Channel, Force: o.Force, DryRun: true,
			seen: func(p *Pack) { after = p },
		})
		if err != nil || after == nil {
			continue
		}
		if _, still := d.missingMods(ctx, after)[mod]; still || d.brokenMod(ctx, after, mod) {
			continue
		}
		entry := after.Lock.Entries[hit.Slug]
		source := model.Modrinth
		if hit.ModrinthID == "" {
			source = model.CurseForge
		}
		out = append(out, Provider{Ref: ref, Name: hit.Name, Slug: hit.Slug, Source: source, Version: entry.Version})
	}
	return out
}

// brokenMod reports whether a requirement on mod is still not met, for a
// version that is out of range.
func (d *Deps) brokenMod(ctx context.Context, p *Pack, mod string) bool {
	for _, m := range d.modProblems(ctx, p) {
		if m.Mod == mod {
			return true
		}
	}
	return false
}

// inPack reports whether the pack has the project already, from either platform.
func inPack(p *Pack, hit SearchHit) bool {
	for _, e := range p.Lock.Entries {
		for _, f := range e.Files {
			if f.ProjectID != "" && (f.ProjectID == hit.ModrinthID || f.ProjectID == hit.CurseForgeID) {
				return true
			}
		}
	}
	return false
}
