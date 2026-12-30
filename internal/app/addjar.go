package app

import (
	"context"
	"path/filepath"
	"slices"

	"github.com/rigerc/packdex/internal/catalog"
	"github.com/rigerc/packdex/internal/jar"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
	"github.com/rigerc/packdex/internal/resolve"
)

// knownJar is a file on disk that a platform has too.
type knownJar struct {
	release platform.Release
	project platform.Project
}

// recognise looks the given files up by their content, all at once, so that a
// jar from Modrinth or CurseForge becomes an entry that can be updated. A file
// that cannot be looked up stays a local one.
func (a *adding) recognise(ctx context.Context) error {
	if a.opts.Source == model.Local {
		return nil
	}
	hashes := map[string]model.Hashes{}
	sizes := map[string]int64{}
	for _, raw := range a.opts.Refs {
		r, err := parseRef(a.dir, raw)
		if err != nil || r.kind != refLocal || a.isEntry(r.value) {
			continue
		}
		// A file that cannot be read is reported when it is added.
		if h, size, err := jar.HashFile(r.value); err == nil {
			hashes[r.value], sizes[r.value] = h, size
		}
	}
	for _, source := range []model.Source{model.Modrinth, model.CurseForge} {
		pl := a.d.Platforms[source]
		if pl == nil {
			continue
		}
		wanted := map[model.Hashes][]string{}
		for path, h := range hashes {
			key := model.Hashes{SHA1: h.SHA1, SHA512: h.SHA512, Fingerprint: 0}
			if source == model.CurseForge {
				key = model.Hashes{SHA1: "", SHA512: "", Fingerprint: h.Fingerprint}
			}
			if _, done := a.known[path]; !done {
				wanted[key] = append(wanted[key], path)
			}
		}
		if len(wanted) == 0 {
			return nil
		}
		if err := a.recogniseOn(ctx, pl, wanted, hashes, sizes); err != nil {
			if ctx.Err() != nil {
				return err
			}
			a.warnings = append(a.warnings, model.Warning{
				Code: model.CodeOf(err), Entries: nil,
				Message: "could not ask " + string(source) + " whether it has the given files, so they may be added as local ones: " + err.Error(),
			})
		}
	}
	return nil
}

func (a *adding) recogniseOn(ctx context.Context, pl platform.Platform, wanted map[model.Hashes][]string, hashes map[string]model.Hashes, sizes map[string]int64) error {
	keys := make([]model.Hashes, 0, len(wanted))
	for h := range wanted {
		keys = append(keys, h)
	}
	found, err := pl.ByHash(ctx, keys)
	if err != nil {
		return err
	}
	var ids []string
	for _, r := range found {
		ids = append(ids, r.File.ProjectID)
	}
	if len(ids) == 0 {
		return nil
	}
	slices.Sort(ids)
	projects, err := pl.Projects(ctx, slices.Compact(ids))
	if err != nil {
		return err
	}
	for h, r := range found {
		project, ok := projects[r.File.ProjectID]
		if !ok || !slices.Contains(model.Types(), project.Type) || a.opts.Type != "" && a.opts.Type != project.Type {
			continue
		}
		project.Source = pl.Name()
		for _, path := range wanted[h] {
			// A fingerprint skips white space, so it does not prove equal content.
			if r.File.Size != sizes[path] || r.File.Hashes.SHA1 != "" && r.File.Hashes.SHA1 != hashes[path].SHA1 {
				continue
			}
			if reason := a.unusable(r, project); reason != "" {
				a.warnings = append(a.warnings, model.Warning{
					Code: model.CodeNoVersion, Entries: nil,
					Message: filepath.Base(path) + " is " + project.Name + " " + r.Version + " from " + string(pl.Name()) + ", but " + reason + ", so it is added as a local file",
				})
				continue
			}
			a.known[path] = knownJar{release: r, project: project}
		}
	}
	return nil
}

// unusable says why a file that a platform has cannot be an entry from there.
func (a *adding) unusable(r platform.Release, p platform.Project) string {
	for _, d := range []*bool{r.File.Distribution, p.Distribution} {
		if d != nil && !*d {
			return "may not be downloaded by other tools"
		}
	}
	m := a.pack.Manifest
	for _, version := range append([]string{m.Minecraft}, m.AcceptMinecraft...) {
		rule := resolve.Rule{Minecraft: version, Pack: m.Minecraft, Loader: m.Loader.Name, Type: p.Type, Channel: "", Pin: r.File.FileID}
		if _, err := resolve.ChooseRelease([]platform.Release{r}, rule); err == nil {
			return ""
		}
	}
	return "is not marked there for Minecraft " + m.Minecraft + " and " + m.Loader.Name
}

// isEntry reports whether the pack already has file as a local entry.
func (a *adding) isEntry(file string) bool {
	rel := "jars/" + filepath.Base(file)
	return a.entryWhere(func(_ string, x manifest.Entry) bool { return x.Path == rel }) != ""
}

// fromPlatform adds a recognised file as an entry of its platform.
func (a *adding) fromPlatform(ctx context.Context, r ref, known knownJar) error {
	p, file := known.project, known.release.File
	var id catalog.Identity
	id.Slug, id.Name, id.Type = p.Slug, p.Name, p.Type
	if p.Source == model.CurseForge {
		id.CurseForgeID = file.ProjectID
	} else {
		id.ModrinthID = file.ProjectID
	}
	r.source, r.value = p.Source, filepath.Base(r.value)
	if key := a.find(id); key != "" {
		return a.existing(ctx, key, id, r, "")
	}
	// An update must not go back to an older release.
	if !model.ChannelRelease.Allows(known.release.Channel) {
		r.channel = known.release.Channel
	}
	before := len(a.keys)
	if err := a.fresh(ctx, id, r, file.FileID); err != nil {
		return err
	}
	a.exact = append(a.exact, a.keys[before:]...)
	return nil
}

// release takes the pins off again that made resolution choose the given files.
// The lock keeps the files until the next update.
func (a *adding) release() error {
	for _, key := range a.exact {
		e, t, ok := a.pack.Manifest.Find(key)
		locked, inLock := a.pack.Lock.Entries[key]
		if !ok || !inLock {
			continue
		}
		e.Pin = ""
		if err := a.pack.setEntry(t, key, e); err != nil {
			return err
		}
		request := e.Request
		locked.Request = &request
		next := copyEntries(a.pack.Lock)
		next.Entries[key] = locked
		a.pack.Lock = next
	}
	return nil
}
