package app

import (
	"context"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/rigerc/packdex/internal/install"
	"github.com/rigerc/packdex/internal/jar"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/pkgio"
	"github.com/rigerc/packdex/internal/platform"
	"github.com/rigerc/packdex/internal/site"
)

// SiteFolder is where the page of a pack goes, in the pack.
const SiteFolder = "website"

// WarnDetailsMissing names projects that the page shows without a description.
const WarnDetailsMissing model.Code = "details_missing"

// SiteRequest says which packs get a page and where the pages go.
type SiteRequest struct {
	WorkDir string
	Packs   []string // pack folders; none is the pack the user is working in
	// Output is "" for SiteFolder in the pack. Several packs need one, since their
	// site belongs to none of them.
	Output   string
	Progress Progress
}

// SitePage is the page of one pack.
type SitePage struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Projects int    `json:"projects"`
}

// SiteResult is the data of packdex site.
type SiteResult struct {
	Output string     `json:"output"`
	Front  string     `json:"front,omitempty"` // the front page of several packs
	Pages  []SitePage `json:"pages"`
}

// Site writes the web page of a pack, or a front page and the pages of several.
// It changes nothing in the packs themselves.
func (d *Deps) Site(ctx context.Context, q SiteRequest) (SiteResult, []model.Warning, error) {
	out := SiteResult{Output: "", Front: "", Pages: []SitePage{}}
	packs, err := d.openSitePacks(q)
	if err != nil {
		return out, nil, err
	}
	dir, err := siteOutput(q, packs)
	if err != nil {
		return out, nil, err
	}
	var warnings []model.Warning
	pages := make([]site.Page, len(packs))
	for i, p := range packs {
		page, found, err := d.sitePage(ctx, p, q.Progress)
		if err != nil {
			return out, warnings, namingPack(err, p, len(packs))
		}
		if len(packs) > 1 {
			for w := range found {
				found[w].Message = page.Name + ": " + found[w].Message
			}
		}
		pages[i], warnings = page, append(warnings, found...)
	}
	if err := nameSlugs(pages); err != nil {
		return out, warnings, err
	}
	written, err := site.Write(dir, pages)
	if err != nil {
		return out, warnings, err
	}
	out.Output, out.Front = dir, written.Front
	for i, page := range pages {
		out.Pages = append(out.Pages, SitePage{Name: page.Name, Path: written.Pages[i], Projects: len(page.Projects)})
	}
	return out, warnings, nil
}

// namingPack adds the pack to an error when there are several.
func namingPack(err error, p *Pack, packs int) error {
	var known *model.Error
	if packs < 2 || !errors.As(err, &known) {
		return err
	}
	named := *known
	named.Message = p.Dir + ": " + known.Message
	return &named
}

func (d *Deps) sitePage(ctx context.Context, p *Pack, progress Progress) (site.Page, []model.Warning, error) {
	var none site.Page
	if err := p.CheckLock(); err != nil {
		return none, nil, err
	}
	files, err := siteFiles(p.Dir)
	if err != nil {
		return none, nil, err
	}
	details, warnings, err := d.siteDetails(ctx, p.Lock, progress)
	if err != nil {
		return none, warnings, err
	}
	if err := d.jarNames(ctx, p, details, progress); err != nil {
		return none, warnings, err
	}
	return site.NewPage(site.Input{Manifest: p.Manifest, Lock: p.Lock, Details: details, Files: files}), warnings, nil
}

// siteFiles lists the files that the pack brings itself, with the content of those
// whose settings the page shows.
func siteFiles(packDir string) ([]site.File, error) {
	files, err := install.PackFiles(packDir)
	if err != nil {
		return nil, err
	}
	out := make([]site.File, len(files))
	for i, f := range files {
		out[i] = site.File{Path: f.Path, Side: f.Side, Data: nil}
		if !site.HasSettings(f.Path) {
			continue
		}
		if out[i].Data, err = readStart(f.Local, site.MaxSettings+1); err != nil {
			return nil, &model.Error{Code: model.CodeInternal, Message: "cannot read " + f.Local, Hint: "", Entries: nil, Err: err}
		}
	}
	return out, nil
}

// readStart reads at most limit bytes of a file.
func readStart(file string, limit int64) ([]byte, error) {
	f, err := os.Open(file) // #nosec G304 -- a regular file in files/
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(io.LimitReader(f, limit))
}

// nameSlugs gives each page its folder, from the name of the pack. When two have
// the same, the later one adds its version.
func nameSlugs(pages []site.Page) error {
	taken := map[string]bool{}
	for i := range pages {
		slug := pkgio.Slug(pages[i].Name)
		if taken[slug] {
			slug = pkgio.Slug(pages[i].Name + "-" + pages[i].Version)
		}
		if taken[slug] {
			return &model.Error{
				Code: model.CodeConflict, Message: "two packs would both get the page " + slug,
				Hint: "Give one of them another name or version in packdex.toml, or name each pack once", Entries: nil, Err: nil,
			}
		}
		taken[slug], pages[i].Slug = true, slug
	}
	return nil
}

// jarNames adds the names that jars give themselves, for mods that the lock names
// after their file. They are downloaded if they are not in the cache, so that the
// page is the same on every computer.
func (d *Deps) jarNames(ctx context.Context, p *Pack, details map[string]site.Details, progress Progress) error {
	files := map[string]model.FileRef{}
	for key, e := range p.Lock.Entries {
		if e.Type == model.TypeMod && site.NamedAfterFile(e) {
			files[key] = e.File()
		}
	}
	if len(files) == 0 {
		return nil
	}
	got, err := reportingFetcher{inner: d.Fetcher(p.Dir), progress: progress}.FetchAll(ctx, files)
	if err != nil {
		return err
	}
	for key, file := range got {
		// A broken jar was reported when it was resolved.
		read, _ := jar.Read(file.Path, p.Lock.Loader.Name)
		named := details[key]
		named.Name = read.Name
		details[key] = named
	}
	return nil
}

func (d *Deps) openSitePacks(q SiteRequest) ([]*Pack, error) {
	if len(q.Packs) == 0 {
		p, err := d.openFrom(q.WorkDir)
		return []*Pack{p}, err
	}
	if d.selected != "" {
		return nil, usage("--pack and pack folders do not go together", "Drop one of the two")
	}
	out := make([]*Pack, len(q.Packs))
	for i, dir := range q.Packs {
		dir = absFrom(q.WorkDir, dir)
		p, err := OpenPack(dir)
		if err != nil {
			var known *model.Error
			if errors.As(err, &known) {
				named := *known
				named.Message = dir + ": " + known.Message
				err = &named
			}
			return nil, err
		}
		out[i] = p
	}
	return out, nil
}

// siteOutput is the folder for the pages. A cloned pack must not choose it with a
// link, and the pages must not become part of a pack.
func siteOutput(q SiteRequest, packs []*Pack) (string, error) {
	if q.Output == "" {
		if len(packs) > 1 {
			return "", usage("a site with several packs needs a folder of its own", "Add --output with a folder, such as --output my-website")
		}
		return filepath.Join(packs[0].Dir, SiteFolder), install.RefuseLinks(packs[0].Dir, SiteFolder)
	}
	dir := absFrom(q.WorkDir, q.Output)
	for _, p := range packs {
		if err := install.CheckTarget(dir, p.Dir, nil); err != nil {
			if model.CodeOf(err) != model.CodeUsage {
				return "", err
			}
			return "", usage("the pages cannot go into "+dir, "Choose a folder that is not a pack itself, above it, or in its files/ or jars/")
		}
	}
	return dir, nil
}

// siteDetails asks the platforms about the projects of a pack, by entry key.
// Without Modrinth the page would lose its themes, icons and descriptions, so
// that is an error. A project that a platform does not describe is only a warning.
//
// Modrinth is asked without the user's token, since the answers go on a page that
// may be public and a token can read private projects.
func (d *Deps) siteDetails(ctx context.Context, l *lock.Lock, progress Progress) (map[string]site.Details, []model.Warning, error) {
	out := map[string]site.Details{}
	keys := slices.Sorted(maps.Keys(l.Entries))
	var ids []string
	for _, key := range keys {
		if f, ok := l.Entries[key].Files[model.Modrinth]; ok {
			ids = append(ids, f.ProjectID)
		}
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	found := map[string]platform.Project{}
	if len(ids) > 0 {
		progress.say(StageLookup, "asking Modrinth about %d projects", len(ids))
		var err error
		if found, err = d.public.Projects(ctx, ids); err != nil {
			return nil, nil, err
		}
	}
	var others, missing []string
	for _, key := range keys {
		e := l.Entries[key]
		if p, ok := found[e.Files[model.Modrinth].ProjectID]; ok {
			out[key] = site.Details{
				Name: p.Name, Description: p.Summary, IconURL: p.IconURL, Categories: p.Categories, Downloads: p.Downloads,
				PageURLs: map[model.Source]string{model.Modrinth: p.PageURL},
			}
			continue
		}
		if _, ok := e.Files[model.CurseForge]; ok {
			others = append(others, key)
		} else if _, ok := e.Files[model.Modrinth]; ok {
			missing = append(missing, key)
		}
	}
	if len(others) > 0 {
		progress.say(StageLookup, "asking about %d projects on CurseForge", len(others))
	}
	down := false
	for _, key := range others {
		if down {
			missing = append(missing, key)
			continue
		}
		id := identityOf(key, l.Entries[key])
		id.ModrinthID = "" // Modrinth does not show it to everyone
		info, err := d.Catalog.Info(ctx, id)
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		if err != nil {
			// Asking for every other one would only add waiting.
			down = platformDown(err)
			missing = append(missing, key)
			continue
		}
		urls := maps.Clone(info.PageURLs)
		delete(urls, model.Modrinth)
		out[key] = site.Details{
			Name: info.Identity.Name, Description: info.Summary, IconURL: info.IconURL, Categories: nil, Downloads: 0, PageURLs: urls,
		}
	}
	if len(missing) == 0 {
		return out, nil, nil
	}
	slices.Sort(missing)
	return out, []model.Warning{{
		Code: WarnDetailsMissing, Message: "some projects have no description or icon on the page, since no platform described them",
		Entries: missing,
	}}, nil
}
