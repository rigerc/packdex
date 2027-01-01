package view

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/httpx"
	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/model"

	"github.com/rigerc/packdex/desktop/internal/view/kit"
)

// searchPageSize is how many results one request asks for. The platforms give
// 50 to 100 at most, so "More results" runs out at about that many.
const searchPageSize = 20

const searchRateLimitCooldown = 3 * time.Second

func isRateLimited(err error) bool {
	if model.CodeOf(err) == model.CodeRateLimited {
		return true
	}
	var se *httpx.StatusError
	return errors.As(err, &se) && se.Status == 429
}

func searchProblem(err error) kit.Problem {
	p := kit.ProblemOf(err)
	if !isRateLimited(err) {
		return p
	}
	if p.Hint == "" {
		p.Hint = "Wait a moment, then try again."
	}
	if model.CodeOf(err) != model.CodeRateLimited {
		p.Message = "Rate limited by the mod source."
	}
	if p.Message == "" {
		p.Message = "Rate limited by the mod source."
	}
	return p
}

// searchKey is one request for results: what to look for, which page of it, and
// a number that asks again for the same words.
type searchKey struct {
	Query  string
	Type   string
	Source string
	Page   int
	Again  int
}

var addSources = []string{"all", string(model.Modrinth), string(model.CurseForge), string(model.GitHub)}

func addSourceLabel(choice string) string {
	if choice == "all" {
		return "All sources"
	}
	return sourceLabel(model.Source(choice))
}

// searchPage answers a searchKey.
type searchPage struct {
	Key      searchKey
	Hits     []app.SearchHit
	Warnings []model.Warning
	Err      error
}

// previewKey names what a preview is about: the type, and the references of the
// projects chosen, joined by a NUL.
type previewKey struct {
	Type string
	Refs string
}

// addPreview is what adding the chosen projects would do.
type addPreview struct {
	Key      previewKey
	Result   app.AddResult
	Warnings []model.Warning
	Err      error
}

// hitRef is how packdex add is told which project a result is: by its ID on a
// platform, which a slug may share with another project.
func hitRef(h app.SearchHit) string {
	switch {
	case h.ModrinthID != "":
		return "mr:" + h.ModrinthID
	case h.CurseForgeID != "":
		return "cf:" + h.CurseForgeID
	default:
		return h.Slug
	}
}

// count writes a number of downloads short: 1.2M, 340K.
func count(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1_000:
		return fmt.Sprintf("%dK", n/1_000)
	default:
		return fmt.Sprint(n)
	}
}

// withCount is the label of a button that acts on n things.
func withCount(verb string, n int) string {
	if n == 0 {
		return verb
	}
	return fmt.Sprintf("%s %d", verb, n)
}

// hitLine is the second line of a search result: where it is from and how
// popular it is.
func hitLine(h app.SearchHit) string {
	parts := []string{}
	if len(h.From) > 0 {
		from := make([]string, 0, len(h.From))
		for _, f := range h.From {
			from = append(from, sourceLabel(model.Source(f)))
		}
		parts = append(parts, strings.Join(from, ", "))
	}
	if h.Downloads > 0 {
		parts = append(parts, count(h.Downloads)+" downloads")
	}
	return strings.Join(parts, " · ")
}

// ratingLine says a rating with its attribution and link, as the command line does.
func ratingLine(r *app.Rating) string {
	if r == nil {
		return ""
	}
	return fmt.Sprintf("★ %.1f (%d) · %s: %s", r.Score, r.Count, r.Attribution, r.URL)
}

func mergeSearchHits(existing, incoming []app.SearchHit) []app.SearchHit {
	out := append([]app.SearchHit{}, existing...)
	for _, h := range incoming {
		merged := false
		for i := range out {
			if canMergeSearchHits(out[i], h) {
				out[i] = mergeSearchHit(out[i], h)
				merged = true
				break
			}
		}
		if !merged {
			out = append(out, h)
		}
	}
	return out
}

func canMergeSearchHits(a, b app.SearchHit) bool {
	if a.Type != "" && b.Type != "" && a.Type != b.Type {
		return false
	}
	if a.ModrinthID != "" && b.ModrinthID != "" && a.ModrinthID != b.ModrinthID {
		return false
	}
	if a.CurseForgeID != "" && b.CurseForgeID != "" && a.CurseForgeID != b.CurseForgeID {
		return false
	}
	if a.ModrinthID != "" && b.ModrinthID != "" {
		return true
	}
	if a.CurseForgeID != "" && b.CurseForgeID != "" {
		return true
	}
	return sameProjectHeuristic(a, b)
}

func sameProjectHeuristic(a, b app.SearchHit) bool {
	aMR, aCF := a.ModrinthID != "", a.CurseForgeID != ""
	bMR, bCF := b.ModrinthID != "", b.CurseForgeID != ""
	crossPlatform := (aMR && !aCF && bCF && !bMR) || (aCF && !aMR && bMR && !bCF)
	if !crossPlatform {
		return false
	}
	as, bs := normIdent(a.Slug), normIdent(b.Slug)
	if as != "" && as == bs {
		return true
	}
	an, bn := normIdent(a.Name), normIdent(b.Name)
	return an != "" && an == bn
}

func mergeSearchHit(a, b app.SearchHit) app.SearchHit {
	out := a
	if out.ModrinthID == "" {
		out.ModrinthID = b.ModrinthID
	}
	if out.CurseForgeID == "" {
		out.CurseForgeID = b.CurseForgeID
	}
	out.From = unionStrings(out.From, b.From)
	if out.Name == "" {
		out.Name = b.Name
	}
	if out.Slug == "" {
		out.Slug = b.Slug
	}
	if out.Summary == "" {
		out.Summary = b.Summary
	}
	if out.PageURL == "" {
		out.PageURL = b.PageURL
	}
	if out.IconURL == "" {
		out.IconURL = b.IconURL
	}
	if b.Downloads > out.Downloads {
		out.Downloads = b.Downloads
	}
	if out.Rating == nil {
		out.Rating = b.Rating
	}
	if out.Type == "" {
		out.Type = b.Type
	}
	return out
}

func unionStrings(a, b []string) []string {
	out := append([]string{}, a...)
	for _, s := range b {
		if slices.Contains(out, s) {
			continue
		}
		out = append(out, s)
	}
	return out
}

func normIdent(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" {
		return ""
	}
	var b strings.Builder
	dash := false
	for _, r := range s {
		isWord := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		if isWord {
			b.WriteRune(r)
			dash = false
			continue
		}
		if !dash {
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

func (au *authoring) packEntries() []app.ListEntry {
	if au == nil || au.entries == nil {
		return nil
	}
	return au.entries()
}

func installedInPack(hit app.SearchHit, entries []app.ListEntry, typ model.Type) bool {
	for _, e := range entries {
		if e.Type != typ {
			continue
		}
		if hit.ModrinthID != "" && e.ModrinthID != "" && hit.ModrinthID == e.ModrinthID {
			return true
		}
		if hit.CurseForgeID != "" && e.CurseForgeID != "" && hit.CurseForgeID == e.CurseForgeID {
			return true
		}
	}
	return false
}

func selectedAddRefs(chosen *ui.Set[string], hits []app.SearchHit, entries []app.ListEntry, typ model.Type) []string {
	refs := make([]string, 0, chosen.Len())
	for _, ref := range sortedKeys(chosen) {
		h, ok := findHitByRef(hits, ref)
		if !ok || installedInPack(h, entries, typ) {
			continue
		}
		refs = append(refs, ref)
	}
	return refs
}

func findHitByRef(hits []app.SearchHit, ref string) (app.SearchHit, bool) {
	for _, h := range hits {
		if hitRef(h) == ref {
			return h, true
		}
	}
	return app.SearchHit{}, false
}

func pruneInstalled(chosen *ui.Set[string], hits []app.SearchHit, entries []app.ListEntry, typ model.Type) {
	for _, h := range hits {
		ref := hitRef(h)
		if chosen.Has(ref) && installedInPack(h, entries, typ) {
			chosen.Delete(ref)
		}
	}
}

// addDialog searches the platforms, shows what adding the chosen projects would
// do, and adds them.
func (au *authoring) addDialog() {
	ui.Dialog(au.addOpen, func(panel ui.Element) {
		panel.Style(s.Width(720), s.MaxWidth(s.Fill))
		query := ui.NewSignal("")
		kind := ui.NewSignal(addTypes[0])
		source := ui.NewSignal(addSources[0])
		search := ui.NewSignal(searchKey{Type: addTypes[0], Source: addSources[0]})
		hits := ui.NewSignalFunc[[]app.SearchHit](nil, nil)
		searchWarnings := ui.NewSignalFunc[[]model.Warning](nil, nil)
		more := ui.NewSignal(false)
		lastRateLimit := ui.NewSignal(time.Time{})
		chosen := ui.NewSet[string]()

		page := ui.NewAsync(search.Get, func(ctx context.Context, k searchKey) (searchPage, error) {
			if au.a.Engine == nil {
				return searchPage{Key: k}, nil
			}
			src := model.Source(k.Source)
			if k.Source == "all" {
				src = ""
			}
			res, err := au.a.Engine.Search(ctx, au.dir, app.SearchOptions{
				Query: k.Query, Type: typeOfChoice(k.Type), Source: src, Limit: searchPageSize, Offset: k.Page * searchPageSize,
			})
			return searchPage{Key: k, Hits: res.Hits, Warnings: res.Warnings, Err: err}, nil
		})
		ui.WatchFunc(page.Get, func(p, _ searchPage) {
			if p.Err != nil {
				if isRateLimited(p.Err) {
					lastRateLimit.Set(time.Now())
				}
				more.Set(false)
				if p.Key.Page == 0 {
					hits.Set(nil) // they answer another question, maybe of another type
					searchWarnings.Set(nil)
				}
				return
			}
			if p.Key.Page == 0 {
				hits.Set(mergeSearchHits(nil, p.Hits))
				searchWarnings.Set(p.Warnings)
			} else {
				hits.Update(func(h []app.SearchHit) []app.SearchHit { return mergeSearchHits(h, p.Hits) })
				if len(p.Warnings) > 0 {
					searchWarnings.Set(p.Warnings)
				}
			}
			pruneInstalled(chosen, hits.Peek(), au.packEntries(), typeOfChoice(kind.Peek()))
			more.Set(len(p.Hits) == searchPageSize)
		}, nil)

		searchNow := func(force bool) {
			if t := lastRateLimit.Peek(); !t.IsZero() && time.Since(t) < searchRateLimitCooldown {
				return
			}
			next := searchKey{Query: strings.TrimSpace(query.Get()), Type: kind.Get(), Source: source.Get()}
			prev := search.Peek()
			if !force && next.Query == prev.Query && next.Type == prev.Type && next.Source == prev.Source {
				return
			}
			chosen.Clear()
			more.Set(false)
			searchWarnings.Set(nil)
			next.Again = prev.Again + 1
			search.Set(next)
		}
		look := func() { searchNow(true) }
		retry := func() {
			if t := lastRateLimit.Peek(); !t.IsZero() && time.Since(t) < searchRateLimitCooldown {
				return
			}
			k := search.Peek()
			k.Again++
			search.Set(k)
		}
		ui.Watch(kind.Get, func(k, _ string) {
			if k != search.Peek().Type {
				searchNow(false)
			}
		})
		ui.Watch(source.Get, func(v, _ string) {
			if v != search.Peek().Source {
				searchNow(false)
			}
		})

		key := ui.NewMemo(func() previewKey {
			refs := selectedAddRefs(chosen, hits.Get(), au.packEntries(), typeOfChoice(kind.Get()))
			return previewKey{Type: kind.Get(), Refs: strings.Join(refs, "\x00")}
		})
		ui.WatchFunc(func() int { return chosen.Len() }, func(_, _ int) {
			pruneInstalled(chosen, hits.Peek(), au.packEntries(), typeOfChoice(kind.Peek()))
		}, nil)
		preview := ui.NewAsync(key.Get, func(ctx context.Context, k previewKey) (addPreview, error) {
			if k.Refs == "" || au.a.Engine == nil {
				return addPreview{Key: k}, nil
			}
			res, warnings, err := au.a.Engine.Add(ctx, au.dir, app.AddOptions{
				Refs: strings.Split(k.Refs, "\x00"), Type: typeOfChoice(k.Type), DryRun: true, Force: true,
			})
			return addPreview{Key: k, Result: res, Warnings: warnings, Err: err}, nil
		})
		canAdd := func() bool {
			refs := selectedAddRefs(chosen, hits.Get(), au.packEntries(), typeOfChoice(kind.Get()))
			if len(refs) == 0 {
				return false
			}
			p := preview.Get()
			return p.Key == key.Get() && p.Err == nil
		}

		ui.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
			kit.DialogTitle("Add to " + au.name())
			ui.Row().Style(s.Gap(8), s.Align(s.End), s.Width(s.Fill)).Children(func() {
				ui.SearchField(query).Placeholder("Search projects").OnSubmit(look).Label("Search").Style(s.Width(s.Fill))
				ui.SelectNamed(kind, addTypes, addTypeLabel).Label("Type")
				ui.SelectNamed(source, addSources, addSourceLabel).Label("Source")
				ui.Button("Search").OnClick(look)
			})
			// A search shows on a line that is there anyway, so that it does not move
			// the results.
			ui.Row().Style(s.Width(s.Fill), s.MinHeight(kit.Scaled(20)), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(func() string {
					ov := au.overview()
					return "Results fit Minecraft " + ov.Minecraft + valueOr(loaderSuffix(ov, kind.Get()), "")
				}).Style(kit.Size(kit.Caption), kit.Muted)
				ui.Spacer()
				ui.Loading(func() { kit.Busy("Searching…") }, func() {
					ui.Show(func() bool { return page.Get().Key != search.Get() }, func() { kit.Busy("Searching…") })
				})
			})
			ui.Column().Style(s.Width(s.Fill), s.Height(room(400, 140, 300)), s.Gap(8)).Children(func() {
				ui.Loading(func() {}, func() {
					ui.Dynamic(func() {
						p := page.Get()
						switch {
						case p.Key != search.Get():
						case p.Err != nil:
							kit.ErrorBlock(func() kit.Problem { return searchProblem(p.Err) }, func() {
								ui.Button("Try again").OnClick(retry)
							})
						case len(hits.Get()) == 0:
							ui.Text("Nothing found.").Style(kit.Muted)
						}
					})
				})
				ui.Dynamic(func() {
					warnings := searchWarnings.Get()
					if len(hits.Get()) == 0 || len(warnings) == 0 {
						return
					}
					ui.Column().Style(s.Gap(2)).Children(func() {
						for _, w := range warnings {
							w := w
							ui.Text(w.Message).Style(kit.Size(kit.Caption), s.TextColor(s.Palette.Warning))
						}
					})
				})
				ui.List(hits.Get, hitRef, func(h app.SearchHit, r ui.ListRow) {
					installed := installedInPack(h, au.packEntries(), typeOfChoice(kind.Peek()))
					ui.Row().Style(s.Width(s.Fill), s.Padding(8), s.Gap(10), s.Align(s.Center)).Children(func() {
						kit.Check(r.Selected)
						kit.Letter(valueOr(h.Name, h.Slug), 34)
						ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
							ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
								ui.Text(valueOr(h.Name, h.Slug)).Style(s.FontWeight(s.Semibold))
								if installed {
									ui.Text("Already in pack").Style(kit.Size(kit.Caption), s.TextColor(s.Palette.TextMuted))
								}
							})
							ui.Text(hitLine(h)).Style(kit.Size(kit.Caption), s.TextColor(s.Palette.TextMuted))
							if h.Summary != "" {
								ui.Text(h.Summary).Style(kit.Size(kit.Caption))
							}
							if h.Rating != nil {
								ui.Text(ratingLine(h.Rating)).Style(kit.Size(kit.Caption), s.TextColor(s.Palette.TextMuted))
							}
						})
					})
				}).SelectMany(chosen).Toggles().SelectionColor(s.Palette.SurfacePressed).Label("Search results").RowLabel(func(h app.SearchHit) string { return valueOr(h.Name, h.Slug) }).
					Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0))
			})
			ui.Show(more.Get, func() {
				ui.Row().Children(func() {
					ui.Button("More results").OnClick(func() {
						if t := lastRateLimit.Peek(); !t.IsZero() && time.Since(t) < searchRateLimitCooldown {
							return
						}
						k := search.Peek()
						k.Page++
						search.Set(k)
					})
				})
			})

			ui.Divider()
			au.addPreviewPane(chosen, key, preview)

			ui.Row().Style(s.Gap(8), s.Justify(s.End), s.Align(s.Center)).Children(func() {
				ui.Button("Cancel").OnClick(func() { au.addOpen.Set(false) })
				ui.PrimaryButton(func() string {
					return withCount("Add", len(selectedAddRefs(chosen, hits.Get(), au.packEntries(), typeOfChoice(kind.Get()))))
				}).Disabled(func() bool { return !canAdd() }).OnClick(func() {
					refs := selectedAddRefs(chosen, hits.Get(), au.packEntries(), typeOfChoice(kind.Peek()))
					if len(refs) == 0 {
						return
					}
					typ := typeOfChoice(kind.Peek())
					au.addOpen.Set(false)
					au.submitAdd(refs, typ)
				})
			})
		})
	})
}

// loaderSuffix names the loader that a search for mods is limited to.
func loaderSuffix(ov app.OverviewResult, kind string) string {
	if kind != addTypes[0] || ov.Loader.Name == "" {
		return ""
	}
	return " and " + loader.Display(ov.Loader.Name)
}

// addTypeLabel is a choice of addTypes as the user reads it.
func addTypeLabel(choice string) string { return typeLabel(typeOfChoice(choice)) + "s" }

// addPreviewPane shows what adding the chosen projects would do.
func (au *authoring) addPreviewPane(chosen *ui.Set[string], key *ui.Memo[previewKey], preview *ui.Async[addPreview]) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(4), s.MinHeight(60)).Children(func() {
		ui.Show(func() bool { return chosen.Len() == 0 }, func() {
			ui.Text("Choose projects to see what adding them changes. Click a result to choose it.").Style(s.TextColor(s.Palette.TextMuted))
		}, func() {
			ui.Text("What this adds").Style(s.FontWeight(s.Semibold))
			ui.Loading(func() { kit.Busy("Checking…") }, func() {
				ui.Dynamic(func() {
					p := preview.Get()
					switch {
					case p.Key != key.Get():
						kit.Busy("Checking…")
					case p.Err != nil:
						kit.ErrorBlock(func() kit.Problem { return kit.ProblemOf(p.Err) })
					default:
						ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(room(470, 90, 150))).Children(func() {
							ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
								kit.ChangeList(func() []app.Change { return p.Result.Changes })
								for _, w := range p.Warnings {
									ui.Text(w.Message).Style(kit.Size(kit.Caption), s.TextColor(s.Palette.Warning))
								}
								for _, sug := range p.Result.Optional {
									ui.Text(fmt.Sprintf("Also useful: %s, optional for %s", valueOr(sug.Name, sug.Slug), sug.For)).Style(kit.Size(kit.Caption), s.TextColor(s.Palette.TextMuted))
								}
							})
						})
					}
				})
			})
		})
	})
}
