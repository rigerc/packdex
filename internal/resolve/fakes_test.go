package resolve

import (
	"context"
	"hash/crc32"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rigerc/packdex/internal/catalog"
	"github.com/rigerc/packdex/internal/jar"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

const (
	mr = model.Modrinth
	cf = model.CurseForge
	mc = "1.21.1"
)

func day(n int) time.Time { return time.Date(2026, 1, n, 0, 0, 0, 0, time.UTC) }

func codeErr(code model.Code) error {
	return &model.Error{Code: code, Message: "fake " + string(code), Hint: "", Entries: nil, Err: nil}
}

// fake is a platform and, through world, its catalog.
type fake struct {
	source   model.Source
	mu       sync.Mutex
	projects map[string]platform.Project
	releases map[string][]platform.Release
	err      error // returned by every call
	hashErr  error
	calls    int
}

func (f *fake) Name() model.Source { return f.source }

func (f *fake) begin() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return f.err
}

func (f *fake) Project(_ context.Context, ref string) (platform.Project, error) {
	if err := f.begin(); err != nil {
		return platform.Project{}, err
	}
	for _, p := range f.projects {
		if p.ID == ref || p.Slug == ref {
			return p, nil
		}
	}
	return platform.Project{}, codeErr(model.CodeNotFound)
}

func (f *fake) Projects(context.Context, []string) (map[string]platform.Project, error) {
	return nil, platform.ErrUnsupported
}

func (f *fake) Search(context.Context, platform.Query) ([]platform.Project, error) {
	return nil, platform.ErrUnsupported
}

func (f *fake) Releases(_ context.Context, id string, filter platform.Filter) ([]platform.Release, error) {
	if err := f.begin(); err != nil {
		return nil, err
	}
	var out []platform.Release
	for _, r := range f.releases[id] {
		if filter.Minecraft == "" || slices.Contains(r.Minecraft, filter.Minecraft) {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fake) Release(_ context.Context, project, file string) (platform.Release, error) {
	if err := f.begin(); err != nil {
		return platform.Release{}, err
	}
	for id, rs := range f.releases {
		for _, r := range rs {
			if r.File.FileID == file && (project == "" || project == id) {
				return r, nil
			}
		}
	}
	return platform.Release{}, codeErr(model.CodeNotFound)
}

func (f *fake) ByHash(_ context.Context, hs []model.Hashes) (map[model.Hashes]platform.Release, error) {
	if err := f.begin(); err != nil {
		return nil, err
	}
	if f.hashErr != nil {
		return nil, f.hashErr
	}
	out := map[model.Hashes]platform.Release{}
	for _, h := range hs {
		for _, rs := range f.releases {
			for _, r := range rs {
				got := r.File.Hashes
				if h.SHA1 != "" && got.SHA1 == h.SHA1 || h.Fingerprint != 0 && got.Fingerprint == h.Fingerprint {
					out[h] = r
				}
			}
		}
	}
	return out, nil
}

func (f *fake) Open(context.Context, model.FileRef) (io.ReadCloser, error) {
	return nil, platform.ErrUnsupported
}

type world struct {
	t        *testing.T
	mr, cf   *fake
	ids      []catalog.Identity
	partial  bool // candidate lists are incomplete
	catErr   error
	modIDs   map[string][]string            // by project ID
	requires map[string]map[string][]string // by project ID
	fetchErr error
	mu       sync.Mutex
	fetched  []string
	lookups  []string // project IDs the catalog was asked for
}

func newWorld(t *testing.T) *world {
	t.Helper()
	mk := func(s model.Source) *fake {
		return &fake{source: s, mu: sync.Mutex{}, projects: map[string]platform.Project{}, releases: map[string][]platform.Release{}, err: nil, hashErr: nil, calls: 0}
	}
	return &world{t: t, mr: mk(mr), cf: mk(cf), ids: nil, partial: false, catErr: nil, modIDs: map[string][]string{}, requires: map[string]map[string][]string{}, fetchErr: nil, mu: sync.Mutex{}, fetched: nil, lookups: nil}
}

func (w *world) on(s model.Source) *fake {
	if s == cf {
		return w.cf
	}
	return w.mr
}

// project registers a project; its ID is "mr-slug" or "cf-slug".
func (w *world) project(s model.Source, slug string) string {
	id := map[model.Source]string{mr: "mr-", cf: "cf-"}[s] + slug
	var p platform.Project
	p.Source, p.ID, p.Slug, p.Name, p.Type = s, id, slug, strings.ToUpper(slug), model.TypeMod
	if s == mr {
		p.Side, p.License = model.SideBoth, "MIT"
	}
	w.on(s).projects[id] = p
	w.modIDs[id] = []string{slug}
	return id
}

// release adds version v of a project. Equal slug and version give equal size
// and filename on both platforms, and equal bytes when same is true.
func (w *world) release(s model.Source, slug, v string, when int, deps ...platform.Dependency) *platform.Release {
	id := w.project(s, slug)
	f := w.on(s)
	name := slug + "-" + v + ".jar"
	fileID := id + "-" + v
	if s == cf {
		fileID = strconv.Itoa(1000 + when)
	}
	size := int64(len(slug)*1000 + len(v)*10 + int(v[len(v)-1]))
	var file model.FileRef
	file.Source, file.ProjectID, file.FileID, file.Filename, file.Size = s, id, fileID, name, size
	if s == mr {
		file.Hashes = model.Hashes{SHA1: "sha1-" + name, SHA512: "sha512-" + name, Fingerprint: 0}
		file.URL = "https://cdn.example/" + name
	}
	f.releases[id] = append(f.releases[id], platform.Release{
		File: file, Name: v, Version: v, Channel: model.ChannelRelease, Published: day(when),
		Minecraft: []string{mc}, Loaders: []string{"neoforge"}, Dependencies: deps,
	})
	return &f.releases[id][len(f.releases[id])-1]
}

// both publishes the same release on both platforms and links the projects.
func (w *world) both(slug, v string, when int) {
	w.release(mr, slug, v, when)
	w.release(cf, slug, v, when)
	w.link(slug)
}

func (w *world) link(slug string) {
	for _, i := range w.ids {
		if i.Slug == slug {
			return
		}
	}
	w.ids = append(w.ids, catalog.Identity{ModDexID: int64(len(w.ids) + 1), ModrinthID: "mr-" + slug, CurseForgeID: "cf-" + slug, Slug: slug, Name: slug, Type: model.TypeMod})
}

func (w *world) Lookup(_ context.Context, ref catalog.Ref) (catalog.Identity, error) {
	w.mu.Lock()
	w.lookups = append(w.lookups, ref.Value)
	w.mu.Unlock()
	if w.catErr != nil {
		return catalog.Identity{}, w.catErr
	}
	for _, i := range w.ids {
		if i.ID(ref.Source) == ref.Value {
			return i, nil
		}
	}
	return catalog.Identity{}, codeErr(model.CodeNotFound)
}

func (w *world) Counterparts(_ context.Context, id catalog.Identity, on model.Source, filter platform.Filter) (catalog.Candidates, error) {
	if w.catErr != nil {
		return catalog.Candidates{}, w.catErr
	}
	out := catalog.Candidates{Items: nil, Complete: !w.partial}
	for _, r := range w.on(on).releases[id.ID(on)] {
		if slices.Contains(r.Minecraft, filter.Minecraft) {
			out.Items = append(out.Items, catalog.Candidate{File: r.File, Version: r.Version, Published: r.Published})
		}
	}
	return out, nil
}

func (w *world) fetch(_ context.Context, _ string, f model.FileRef) (Download, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.fetched = append(w.fetched, f.Filename)
	if w.fetchErr != nil {
		return Download{}, w.fetchErr
	}
	return Download{
		Hashes:   model.Hashes{SHA1: "sha1-" + f.Filename, SHA512: "sha512-" + f.Filename, Fingerprint: crc32.ChecksumIEEE([]byte(f.Filename))},
		Size:     42,
		Metadata: w.metadata(f.ProjectID),
	}, nil
}

// metadata is what the jars of a project say: its mods in version 1, and no
// nested jars.
func (w *world) metadata(project string) jar.Metadata {
	out := jar.Metadata{Name: "", Mods: map[string]string{}, Nested: map[string]string{}, Requires: map[string][]model.Requirement{}}
	for _, id := range w.modIDs[project] {
		out.Mods[id] = "1"
	}
	for id, ranges := range w.requires[project] {
		for _, r := range ranges {
			out.Requires[id] = append(out.Requires[id], model.Requirement{Range: r, Side: model.SideBoth})
		}
	}
	return out
}

func (w *world) resolver() *Resolver {
	return &Resolver{
		Platforms: map[model.Source]platform.Platform{mr: w.mr, cf: w.cf},
		Catalog:   w, GitHub: nil, Fetch: w.fetch, Concurrency: 3, Force: false,
	}
}

func testManifest(entries map[string]manifest.Entry) *manifest.Manifest {
	var m manifest.Manifest
	m.Minecraft = mc
	m.Loader = model.Loader{Name: "neoforge", Version: "21.1.1"}
	m.Prefer = []model.Source{mr, cf}
	m.Mods = entries
	return &m
}

func entry(req manifest.Request) manifest.Entry {
	var e manifest.Entry
	e.Request = req
	return e
}

func plain(keys ...string) map[string]manifest.Entry {
	out := map[string]manifest.Entry{}
	for _, k := range keys {
		out[k] = entry(manifest.Request{})
	}
	return out
}

func from(s model.Source) manifest.Entry {
	var r manifest.Request
	r.Source = s
	return entry(r)
}

func required(project string) platform.Dependency {
	return platform.Dependency{Kind: platform.DependencyRequired, ProjectID: project, VersionID: ""}
}

func exactly(project, version string) platform.Dependency {
	return platform.Dependency{Kind: platform.DependencyRequired, ProjectID: project, VersionID: version}
}

func incompatible(project string) platform.Dependency {
	return platform.Dependency{Kind: platform.DependencyIncompatible, ProjectID: project, VersionID: ""}
}

func resolveOK(t *testing.T, r *Resolver, m *manifest.Manifest, current *lock.Lock, keys ...string) Result {
	t.Helper()
	res, err := r.Resolve(context.Background(), m, current, keys)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	return res
}
