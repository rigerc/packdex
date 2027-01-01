package app

import (
	"cmp"
	"context"

	"github.com/rigerc/packdex/internal/catalog"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

// ReviewsAttribution must be shown, with its link, wherever a rating is shown.
const ReviewsAttribution = "Reviews from ModDex"

// SearchOptions is one search.
type SearchOptions struct {
	Query  string
	Type   model.Type   // "" means mod
	Source model.Source // "" means all sources
	Limit  int
	// Offset skips that many of the first results, to show the next ones. The
	// platforms answer with 50 to 100 results at most, so an offset reaches
	// that far and no further.
	Offset int
}

// searchPage is how many results a page has when an offset is given without a
// limit.
const searchPage = 20

// Rating is a ModDex review summary with its attribution.
type Rating struct {
	Score       float64 `json:"score"`
	Count       int     `json:"count"`
	URL         string  `json:"url"`
	Attribution string  `json:"attribution"`
}

// SearchHit is one search result.
type SearchHit struct {
	Name         string     `json:"name"`
	Slug         string     `json:"slug"`
	Type         model.Type `json:"type"`
	Summary      string     `json:"summary"`
	From         []string   `json:"from"`
	PageURL      string     `json:"page_url"`
	ModrinthID   string     `json:"modrinth_id,omitempty"`
	CurseForgeID string     `json:"curseforge_id,omitempty"`
	Rating       *Rating    `json:"rating"` // null: unavailable
	// IconURL is on the platform's own host, and Downloads is what it counts.
	IconURL   string `json:"icon_url,omitempty"`
	Downloads int64  `json:"downloads,omitempty"`
}

// SearchResult is the data of packdex search.
type SearchResult struct {
	Minecraft string          `json:"minecraft,omitempty"`
	Loader    string          `json:"loader,omitempty"`
	Hits      []SearchHit     `json:"hits"`
	Warnings  []model.Warning `json:"warnings,omitempty"`
}

func ratingOf(r *catalog.Rating) *Rating {
	if r == nil {
		return nil
	}
	return &Rating{Score: r.Score, Count: r.Count, URL: r.URL, Attribution: ReviewsAttribution}
}

// Search looks projects up, filtered by the pack around dir when there is one.
func (d *Deps) Search(ctx context.Context, dir string, o SearchOptions) (SearchResult, error) {
	out := SearchResult{Minecraft: "", Loader: "", Hits: []SearchHit{}}
	if o.Type == "" {
		o.Type = model.TypeMod
	}
	if o.Source != "" && o.Source != model.Modrinth && o.Source != model.CurseForge && o.Source != model.GitHub {
		return out, &model.Error{Code: model.CodeUsage, Message: "--source must be modrinth, curseforge or github", Hint: "", Entries: nil, Err: nil}
	}
	q := platform.Query{Text: o.Query, Type: o.Type, Minecraft: "", Loader: "", Limit: o.Limit, Source: o.Source}
	limit := o.Limit
	if o.Offset > 0 {
		limit = cmp.Or(o.Limit, searchPage)
		q.Limit = o.Offset + limit
	}
	pack, err := d.openIfClear(dir)
	switch {
	case model.CodeOf(err) == model.CodePackNotFound:
	case err != nil:
		return out, err
	default:
		q.Minecraft = pack.Manifest.Minecraft
		if o.Type == model.TypeMod {
			q.Loader = pack.Manifest.Loader.Name
		}
	}
	out.Minecraft, out.Loader = q.Minecraft, q.Loader
	hits, err := d.Catalog.Search(ctx, q)
	if err != nil {
		return out, err
	}
	if d.Catalog != nil {
		out.Warnings = append(out.Warnings, d.Catalog.Warnings()...)
	}
	hits = hits[min(max(o.Offset, 0), len(hits)):]
	if limit > 0 && len(hits) > limit {
		hits = hits[:limit]
	}
	for _, h := range hits {
		out.Hits = append(out.Hits, SearchHit{
			Name: h.Identity.Name, Slug: h.Identity.Slug, Type: h.Identity.Type, Summary: h.Summary, From: h.From,
			PageURL: h.PageURL, ModrinthID: h.Identity.ModrinthID, CurseForgeID: h.Identity.CurseForgeID, Rating: ratingOf(h.Rating),
			IconURL: h.IconURL, Downloads: h.Downloads,
		})
	}
	return out, nil
}
