// Package direct implements catalog.Catalog with only the platform APIs. It
// never links projects across platforms: names and slugs are shared by
// different mods, so an Identity it returns has one platform's ID.
package direct

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/rigerc/packdex/internal/catalog"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

const name = "direct"

// Catalog is safe for concurrent use.
type Catalog struct {
	platforms map[model.Source]platform.Platform
	prefer    []model.Source

	mu       sync.Mutex
	warnings []model.Warning
}

var _ catalog.Catalog = (*Catalog)(nil)

// New builds a Catalog. An empty prefer means Modrinth then CurseForge.
func New(platforms map[model.Source]platform.Platform, prefer []model.Source) *Catalog {
	if len(prefer) == 0 {
		prefer = []model.Source{model.Modrinth, model.CurseForge}
	}
	return &Catalog{platforms: platforms, prefer: slices.Clone(prefer), mu: sync.Mutex{}, warnings: nil}
}

// Name implements catalog.Catalog.
func (c *Catalog) Name() string { return name }

// Warnings lists platforms whose search failed while another answered.
func (c *Catalog) Warnings() []model.Warning {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.warnings)
}

// order is the catalog platforms, preferred ones first.
func (c *Catalog) order() []model.Source {
	var out []model.Source
	for _, s := range append(slices.Clone(c.prefer), model.Modrinth, model.CurseForge) {
		if (s == model.Modrinth || s == model.CurseForge) && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// Search implements catalog.Catalog. Results alternate between the platforms so
// a limit keeps the best of both.
func (c *Catalog) Search(ctx context.Context, q platform.Query) ([]catalog.Hit, error) {
	var lists [][]platform.Project
	var failures []error
	var failed []model.Source
	var keyErr error
	for _, source := range c.order() {
		if q.Source != "" && q.Source != source {
			continue
		}
		p, ok := c.platforms[source]
		if !ok {
			continue
		}
		found, err := p.Search(ctx, q)
		switch {
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case errors.Is(err, platform.ErrUnsupported):
			// e.g. GitHub has no search; skip as no result
		case model.CodeOf(err) == model.CodeKeyMissing:
			keyErr = err
		case err != nil:
			failures, failed = append(failures, err), append(failed, source)
		default:
			lists = append(lists, found)
		}
	}
	if len(lists) == 0 {
		if q.Source == model.GitHub {
			return []catalog.Hit{}, nil
		}
		if len(failures) > 0 {
			return nil, failures[0]
		}
		if q.Source != "" && keyErr == nil {
			return []catalog.Hit{}, nil
		}
		return nil, keyErr
	}
	for i, source := range failed {
		c.warn(source, failures[i])
	}
	return merge(lists, q.Limit), nil
}

func merge(lists [][]platform.Project, limit int) []catalog.Hit {
	var hits []catalog.Hit
	for i, more := 0, true; more; i++ {
		more = false
		for _, list := range lists {
			if i >= len(list) {
				continue
			}
			more = true
			p := list[i]
			hits = append(hits, catalog.Hit{
				Identity: identity(p),
				Summary:  p.Summary,
				From:     []string{string(p.Source)},
				PageURL:  p.PageURL,
				Rating:   nil, IconURL: p.IconURL, Downloads: p.Downloads,
			})
		}
	}
	if limit > 0 && len(hits) > limit {
		hits = hits[:limit]
	}
	return hits
}

func (c *Catalog) warn(source model.Source, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	w := model.Warning{Code: model.CodePlatform, Message: "search on " + string(source) + " failed: " + err.Error(), Entries: nil}
	if !slices.ContainsFunc(c.warnings, func(have model.Warning) bool { return have.Message == w.Message }) {
		c.warnings = append(c.warnings, w)
	}
}

func identity(p platform.Project) catalog.Identity {
	id := catalog.Identity{Slug: p.Slug, Name: p.Name}
	id.Type = p.Type
	switch p.Source {
	case model.Modrinth:
		id.ModrinthID = p.ID
	case model.CurseForge:
		id.CurseForgeID = p.ID
	}
	return id
}

// Lookup implements catalog.Catalog. A bare value is tried on the preferred
// platforms in order; any failure other than a miss stops, so an outage cannot
// silently select a same-named project elsewhere.
func (c *Catalog) Lookup(ctx context.Context, ref catalog.Ref) (catalog.Identity, error) {
	sources := c.prefer
	if ref.Source != "" {
		sources = []model.Source{ref.Source}
	}
	var keyErr error
	for _, source := range sources {
		if source != model.Modrinth && source != model.CurseForge {
			continue
		}
		p, ok := c.platforms[source]
		if !ok {
			continue
		}
		project, err := p.Project(ctx, ref.Value)
		switch code := model.CodeOf(err); {
		case err == nil:
			if ref.Type == "" || project.Type == "" || project.Type == ref.Type {
				project.Source = source
				return identity(project), nil
			}
		case code == model.CodeKeyMissing:
			keyErr = err
		case code != model.CodeNotFound:
			return catalog.Identity{}, err
		}
	}
	// A named platform that needs a key was never asked.
	if keyErr != nil && ref.Source != "" {
		return catalog.Identity{}, keyErr
	}
	hint := "check the spelling, or search for it"
	// Modrinth reports a project it may not show, and a bad token, as not found.
	if ref.Source == "" || ref.Source == model.Modrinth {
		hint += ". A private Modrinth project needs a valid MODRINTH_TOKEN"
	}
	if keyErr != nil {
		hint = "CurseForge was not searched: set CURSEFORGE_API_KEY"
	}
	return catalog.Identity{}, &model.Error{Code: model.CodeNotFound, Message: "no project " + ref.Value, Hint: hint, Entries: nil, Err: nil}
}

// Counterparts implements catalog.Catalog. Without the other platform's ID, or
// without its key, the list is empty and incomplete, never proof of absence.
func (c *Catalog) Counterparts(ctx context.Context, id catalog.Identity, on model.Source, f platform.Filter) (catalog.Candidates, error) {
	var none catalog.Candidates
	p, ok := c.platforms[on]
	if !ok || id.ID(on) == "" {
		return none, nil
	}
	releases, err := p.Releases(ctx, id.ID(on), f)
	switch code := model.CodeOf(err); {
	case code == model.CodeKeyMissing, code == model.CodeNotFound, errors.Is(err, platform.ErrUnsupported):
		return none, nil
	case err != nil:
		return none, err
	}
	out := catalog.Candidates{Items: nil, Complete: true}
	for _, r := range releases {
		out.Items = append(out.Items, catalog.Candidate{File: r.File, Version: r.Version, Published: r.Published})
	}
	return out, nil
}

// Info implements catalog.Catalog. Text and license come from the first
// platform that answers, Modrinth first as SPEC section 6.3 asks.
func (c *Catalog) Info(ctx context.Context, id catalog.Identity) (catalog.Info, error) {
	info := catalog.Info{
		Identity:        id,
		Summary:         "",
		License:         "",
		PageURLs:        map[model.Source]string{},
		IconURL:         "",
		Archived:        false,
		Delisted:        false,
		Rating:          nil,
		Disclosures:     nil,
		ModDexAvailable: false,
	}
	var failure error
	answered := false
	for _, source := range []model.Source{model.Modrinth, model.CurseForge} {
		p, ok := c.platforms[source]
		if !ok || id.ID(source) == "" {
			continue
		}
		project, err := p.Project(ctx, id.ID(source))
		if err != nil {
			if failure == nil || model.CodeOf(failure) == model.CodeKeyMissing {
				failure = err
			}
			continue
		}
		answered = true
		if info.Summary == "" {
			info.Summary = project.Summary
		}
		if info.IconURL == "" {
			info.IconURL = project.IconURL
		}
		if info.License == "" {
			info.License = project.License
		}
		if info.Identity.Name == "" {
			info.Identity.Name, info.Identity.Slug, info.Identity.Type = project.Name, project.Slug, project.Type
		}
		if project.PageURL != "" {
			info.PageURLs[source] = project.PageURL
		}
		info.Archived = info.Archived || project.Archived
	}
	switch {
	case ctx.Err() != nil:
		return catalog.Info{}, ctx.Err()
	case answered:
		return info, nil
	case failure != nil:
		return catalog.Info{}, failure
	default:
		return catalog.Info{}, &model.Error{Code: model.CodeNotFound, Message: "no platform can describe " + id.Name, Hint: "", Entries: nil, Err: nil}
	}
}
