package app

import (
	"context"
	"maps"
	"slices"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/rigerc/packdex/internal/license"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
	"github.com/rigerc/packdex/internal/resolve"
)

// Kinds of audit findings.
const (
	FindDelisted       = "delisted"
	FindArchived       = "archived"
	FindIncompatible   = "incompatible"
	FindUnpaired       = "unpaired"
	FindMissingLicense = "missing_license"
	FindUnknownLicense = "unknown_license"
	FindDisclosure     = "disclosure"
	FindModMissing     = string(resolve.WarnModMissing)
	FindModVersion     = string(resolve.WarnModVersion)
)

// Finding is one thing worth a look.
type Finding struct {
	Key    string `json:"key"`
	Kind   string `json:"kind"`
	Detail string `json:"detail"`
}

// AuditResult is the data of packdex audit. Unchecked entries had no ModDex
// data, so their delisting and disclosures are unknown. While there are Unread
// jars, or the pack has mod jars outside the lock, what mods need of each other
// is not checked on their side, nor at all while mods are Unlocked.
type AuditResult struct {
	Entries   int       `json:"entries"`
	Findings  []Finding `json:"findings"`
	Unchecked []string  `json:"moddex_unavailable"`
	Unread    []string  `json:"jars_unread"`
	Unlisted  bool      `json:"jars_unlisted"`
	Unlocked  []string  `json:"not_locked"`
}

type audited struct {
	findings  []Finding
	unchecked bool
	warning   *model.Warning
}

// Audit reports risks in the locked entries. With strict, any finding is an
// error.
func (d *Deps) Audit(ctx context.Context, dir string, strict bool) (AuditResult, []model.Warning, error) {
	out := AuditResult{Entries: 0, Findings: []Finding{}, Unchecked: []string{}, Unread: []string{}, Unlisted: false, Unlocked: []string{}}
	pack, err := openFrom(dir)
	if err != nil {
		return out, nil, err
	}
	var warnings []model.Warning
	if err := pack.CheckLock(); err != nil {
		if model.CodeOf(err) != model.CodeLockStale {
			return out, nil, err
		}
		warnings = append(warnings, model.Warning{Code: model.CodeLockStale, Message: "auditing packdex.lock, which does not match packdex.toml", Entries: nil})
	}
	keys := slices.Sorted(maps.Keys(pack.Lock.Entries))
	out.Entries = len(keys)
	needs := platform.Needs{Projects: nil, Releases: nil, Hashes: nil, Newest: nil}
	for _, key := range keys {
		e := pack.Lock.Entries[key]
		if e.Source.Counterpart() == "" {
			continue
		}
		needs.Projects = append(needs.Projects, e.Files[model.Modrinth].ProjectID)
		if e.Source == model.Modrinth {
			needs.Releases = append(needs.Releases, e.File().FileID)
		}
	}
	platform.Warm(ctx, d.Platforms[model.Modrinth], needs)
	results := make([]audited, len(keys))
	var group errgroup.Group
	group.SetLimit(max(1, d.Config.Concurrency))
	for i, key := range keys {
		group.Go(func() error {
			results[i] = d.auditEntry(ctx, pack.Lock, key)
			return nil
		})
	}
	_ = group.Wait() // failures become warnings
	if err := ctx.Err(); err != nil {
		return out, warnings, err
	}
	for i, r := range results {
		out.Findings = append(out.Findings, r.findings...)
		if r.unchecked {
			out.Unchecked = append(out.Unchecked, keys[i])
		}
		if r.warning != nil {
			warnings = append(warnings, *r.warning)
		}
	}
	read := copyEntries(pack.Lock)
	readCached(ctx, d.Fetcher(pack.Dir), read)
	out.Unread = append(out.Unread, resolve.Unread(read)...)
	out.Unlisted = shipsJars(pack.Dir)
	out.Unlocked = append(out.Unlocked, resolve.Unlocked(pack.Lock, pack.Manifest)...)
	for _, p := range resolve.CheckMods(read, pack.Manifest, out.Unlisted || len(out.Unlocked) > 0) {
		out.Findings = append(out.Findings, Finding{Key: p.Key, Kind: string(p.Code), Detail: p.String()})
	}
	slices.SortStableFunc(out.Findings, func(a, b Finding) int { return strings.Compare(a.Key, b.Key) })
	if strict && len(out.Findings) > 0 {
		var entries []string
		for _, f := range out.Findings {
			entries = append(entries, f.Key)
		}
		return out, warnings, &model.Error{Code: model.CodeStrict, Message: "audit found problems", Hint: "Run without --strict to only report them", Entries: slices.Compact(entries), Err: nil}
	}
	return out, warnings, nil
}

func (d *Deps) auditEntry(ctx context.Context, l *lock.Lock, key string) audited {
	e := l.Entries[key]
	out := audited{findings: nil, unchecked: false, warning: nil}
	add := func(kind, detail string) {
		out.findings = append(out.findings, Finding{Key: key, Kind: kind, Detail: detail})
	}
	failed := func(err error) {
		out.warning = &model.Warning{Code: model.CodeOf(err), Message: key + ": could not be checked completely: " + err.Error(), Entries: []string{key}}
	}

	if e.Pairing == model.PairPending || e.Pairing == model.PairSize {
		add(FindUnpaired, "pairing is "+string(e.Pairing))
	}
	// The source is set aside: a local file would hide what the license says.
	decision, _ := license.Decide(license.Input{Redistribute: nil, Distribution: nil, Source: model.URL, License: e.License})
	switch {
	case e.License == "":
		add(FindMissingLicense, "no license is recorded")
	case decision == license.BundleWarn:
		add(FindUnknownLicense, e.License+" is not a recognised license")
	}
	if e.Source.Counterpart() == "" {
		out.unchecked = true
		return out
	}

	info, err := d.Catalog.Info(ctx, identityOf(key, e))
	switch {
	case model.CodeOf(err) == model.CodeNotFound:
		add(FindDelisted, "no longer found on "+string(e.Source))
	case err != nil:
		failed(err)
		out.unchecked = true
	default:
		out.unchecked = !info.ModDexAvailable
		if info.Delisted {
			add(FindDelisted, "delisted according to ModDex")
		}
		if info.Archived {
			add(FindArchived, "the project is archived")
		}
		for _, x := range info.Disclosures {
			add(FindDisclosure, strings.TrimSpace(x.Kind+": "+x.Text))
		}
	}

	pl := d.Platforms[e.Source]
	if pl == nil {
		return out
	}
	release, err := pl.Release(ctx, e.File().ProjectID, e.File().FileID)
	if err != nil {
		if model.CodeOf(err) == model.CodeNotFound {
			add(FindDelisted, "the locked file is no longer on "+string(e.Source))
		} else {
			failed(err)
		}
		return out
	}
	for _, dep := range release.Dependencies {
		if dep.Kind != platform.DependencyIncompatible || dep.ProjectID == "" {
			continue
		}
		for _, other := range slices.Sorted(maps.Keys(l.Entries)) {
			rec, ok := l.Entries[other].Files[e.Source]
			if other != key && ok && rec.ProjectID == dep.ProjectID && (dep.VersionID == "" || dep.VersionID == rec.FileID) {
				add(FindIncompatible, "declared incompatible with "+other)
			}
		}
	}
	return out
}
