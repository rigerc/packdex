package pkgio

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

// lookups is how many single-file requests run at once.
const lookups = 8

func (b *builder) curseForge(ctx context.Context) error {
	data, err := b.src.bytes("manifest.json")
	if err != nil {
		return err
	}
	var m cfManifest
	if err := json.Unmarshal(data, &m); err != nil {
		e := invalid("manifest.json is not valid")
		e.Err = err
		return e
	}
	if m.ManifestType != "minecraftModpack" || m.ManifestVersion != 1 {
		return invalid("only version 1 Minecraft modpack manifests are supported")
	}
	packLoader, err := cfPackLoader(m)
	if err != nil {
		return err
	}
	if err := b.setVersions(m.Name, m.Version, m.Minecraft.Version, packLoader); err != nil {
		return err
	}
	if m.Author != "" {
		b.out.Manifest.Authors = []string{m.Author}
	}
	b.curseMemory(m.Minecraft.RecommendedRAM)
	if len(m.Files) > 0 {
		if err := b.curseFiles(ctx, m.Files); err != nil {
			return err
		}
	}
	folder := m.Overrides
	if folder == "" {
		folder = "overrides"
	}
	if err := model.CheckRelPath(folder); err != nil {
		return err
	}
	return b.overrides(ctx, []overrideDir{{prefix: folder, side: model.SideBoth}})
}

func cfPackLoader(m cfManifest) (model.Loader, error) {
	found := model.Loader{Name: "", Version: ""}
	for _, l := range m.Minecraft.ModLoaders {
		name, v, _ := strings.Cut(l.ID, "-")
		if !loader.Valid(name) {
			return found, invalid("the pack needs %s; only %s are supported", strconv.Quote(l.ID), loader.Supported())
		}
		if found.Name != "" && found.Name != name {
			return found, severalLoaders()
		}
		if found.Version == "" || l.Primary {
			found = model.Loader{Name: name, Version: strings.TrimPrefix(v, m.Minecraft.Version+"-")}
		}
	}
	return found, nil
}

// curseMemory takes over the recommended memory. A value that is no memory size
// is dropped: the pack works without it. 0 is what some tools write for none.
func (b *builder) curseMemory(raw json.RawMessage) {
	text := string(raw)
	if text == "" || text == "null" || text == "0" {
		return
	}
	size, err := model.ParseMemory(text + "M")
	if err != nil {
		b.warn("recommendedRam is not a memory size in MB, so it was dropped")
		return
	}
	b.out.Manifest.Java.Client.Memory = size
	b.out.Manifest.Format = manifest.FormatJava
}

func (b *builder) curseFiles(ctx context.Context, files []cfFile) error {
	if b.opts.CurseForge == nil {
		return failf(model.CodeKeyMissing, "Set CURSEFORGE_API_KEY", "importing a CurseForge pack needs a CurseForge API key")
	}
	if b.opts.Fetcher == nil {
		return failf(model.CodeInternal, "", "no downloader to compute sha512")
	}
	if len(files) > b.src.limits.Files {
		return invalid("the pack lists more than %d files", b.src.limits.Files)
	}
	releases, err := b.curseReleases(ctx, files)
	if err != nil {
		return err
	}
	ids := make([]string, len(files))
	refs := map[string]model.FileRef{}
	for i, f := range files {
		ids[i] = strconv.FormatInt(f.ProjectID, 10)
		ref := releases[i].File
		ref.Source = model.CurseForge
		refs[ids[i]+":"+strconv.FormatInt(f.FileID, 10)] = ref
	}
	projects, err := lookupProjects(ctx, b.opts.CurseForge, ids)
	if err != nil {
		return err
	}
	results, err := b.opts.Fetcher.FetchAll(ctx, refs)
	if err != nil {
		return fmt.Errorf("download files to compute sha512: %w", err)
	}
	order := make([]int, len(files))
	for i := range order {
		order[i] = i
	}
	// Sorting by ID keeps -2 suffixes the same whatever order the pack lists.
	sortByIDs(order, files)
	for _, i := range order {
		f, release := files[i], releases[i]
		id := strconv.FormatInt(f.ProjectID, 10)
		project := projects[id]
		result := results[id+":"+strconv.FormatInt(f.FileID, 10)]
		ref := refs[id+":"+strconv.FormatInt(f.FileID, 10)]
		ref.ProjectID, ref.FileID = id, strconv.FormatInt(f.FileID, 10)
		ref.URL, ref.Size, ref.Hashes = "", result.Size, result.Hashes
		if ref.Distribution == nil {
			ref.Distribution = project.Distribution
		}
		typ := project.Type
		if typ == "" {
			// Without a platform type the file name is all there is.
			typ = model.TypeMod
			if strings.HasSuffix(strings.ToLower(ref.Filename), ".zip") {
				typ = model.TypeResourcePack
			}
		}
		slug := project.Slug
		if slug == "" {
			slug = stem(ref.Filename)
		}
		in := newIncoming(typ, slug, project.Name, release.Version, ref, project.Side, "")
		in.entry.License, in.deps = project.License, release.Dependencies
		if !f.Required {
			off := false
			in.rule.Optional, in.rule.Default = true, &off
		}
		if _, err := b.add(in); err != nil {
			return err
		}
	}
	return nil
}

// curseReleases looks up every file, in bulk if CurseForge can and else a few at
// a time, in the given order.
func (b *builder) curseReleases(ctx context.Context, files []cfFile) ([]platform.Release, error) {
	ids := make([]string, len(files))
	for i, f := range files {
		ids[i] = strconv.FormatInt(f.FileID, 10)
	}
	platform.Warm(ctx, b.opts.CurseForge, platform.Needs{Projects: nil, Releases: ids, Hashes: nil, Newest: nil})
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	releases := make([]platform.Release, len(files))
	var (
		wg    sync.WaitGroup
		once  sync.Once
		first error
	)
	slots := make(chan struct{}, lookups)
	for i, f := range files {
		slots <- struct{}{}
		if ctx.Err() != nil {
			break
		}
		wg.Go(func() {
			defer func() { <-slots }()
			r, err := b.opts.CurseForge.Release(ctx, strconv.FormatInt(f.ProjectID, 10), strconv.FormatInt(f.FileID, 10))
			if err != nil {
				once.Do(func() {
					first = fmt.Errorf("look up CurseForge file %d of project %d: %w", f.FileID, f.ProjectID, err)
					cancel()
				})
				return
			}
			releases[i] = r
		})
	}
	wg.Wait()
	if first == nil {
		first = ctx.Err()
	}
	return releases, first
}

func sortByIDs(order []int, files []cfFile) {
	slices.SortStableFunc(order, func(x, y int) int {
		return cmp.Or(cmp.Compare(files[x].ProjectID, files[y].ProjectID), cmp.Compare(files[x].FileID, files[y].FileID))
	})
}
