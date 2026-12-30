package app

import (
	"context"
	"maps"
	"path/filepath"
	"slices"

	"github.com/rigerc/packdex/internal/install"
	"github.com/rigerc/packdex/internal/jar"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
	"github.com/rigerc/packdex/internal/site"
)

// WarnDetailsMissing names projects that the page shows without a description.
const WarnDetailsMissing model.Code = "details_missing"

// SiteRequest says which pack gets a page and where the page goes.
type SiteRequest struct {
	WorkDir  string
	Pack     string // pack folder; "" is the pack the user is working in
	Output   string // "" is dist/site of the pack
	Progress Progress
}

// SitePage is one written page.
type SitePage struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Projects int    `json:"projects"`
}

// SiteResult is the data of packdex site.
type SiteResult struct {
	Output string     `json:"output"`
	Pages  []SitePage `json:"pages"`
}

// Site writes the web page of a pack. It changes nothing in the pack itself.
func (d *Deps) Site(ctx context.Context, q SiteRequest) (SiteResult, []model.Warning, error) {
	out := SiteResult{Output: "", Pages: []SitePage{}}
	p, err := openSitePack(q)
	if err != nil {
		return out, nil, err
	}
	if err := p.CheckLock(); err != nil {
		return out, nil, err
	}
	dir, err := siteOutput(q, p.Dir)
	if err != nil {
		return out, nil, err
	}
	files, err := install.PackFiles(p.Dir)
	if err != nil {
		return out, nil, err
	}
	details, warnings, err := d.siteDetails(ctx, p.Lock, q.Progress)
	if err != nil {
		return out, warnings, err
	}
	if err := d.jarNames(ctx, p, details, q.Progress); err != nil {
		return out, warnings, err
	}
	page := site.NewPage(site.Input{Manifest: p.Manifest, Lock: p.Lock, Details: details, Files: files})
	path, err := site.Write(dir, page)
	if err != nil {
		return out, warnings, err
	}
	out.Output = dir
	out.Pages = append(out.Pages, SitePage{Name: page.Name, Path: path, Projects: len(page.Projects)})
	return out, warnings, nil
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
		read, _ := jar.Read(file.Path)
		named := details[key]
		named.Name = read.Name
		details[key] = named
	}
	return nil
}

func openSitePack(q SiteRequest) (*Pack, error) {
	if q.Pack == "" {
		return openFrom(q.WorkDir)
	}
	return OpenPack(absFrom(q.WorkDir, q.Pack))
}

// siteOutput is the folder for the pages. A cloned pack must not choose it with a
// link, and the pages must not become part of the pack.
func siteOutput(q SiteRequest, packDir string) (string, error) {
	if q.Output == "" {
		return filepath.Join(packDir, "dist", "site"), install.RefuseLinks(packDir, "dist", "site")
	}
	dir := absFrom(q.WorkDir, q.Output)
	if err := install.CheckTarget(dir, packDir, nil); err != nil {
		if model.CodeOf(err) != model.CodeUsage {
			return "", err
		}
		return "", usage("the pages cannot go into "+dir, "Choose a folder that is not the pack itself, above it, or in its files/ or jars/")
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
		progress.say("asking Modrinth about %d projects", len(ids))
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
		progress.say("asking about %d projects on CurseForge", len(others))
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
