package app

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1" // #nosec G505 -- the platforms publish sha1
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rigerc/packdex/internal/catalog"
	"github.com/rigerc/packdex/internal/catalog/direct"
	"github.com/rigerc/packdex/internal/httpx"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
	"github.com/rigerc/packdex/internal/platform/github"
	"github.com/rigerc/packdex/internal/userconfig"
)

const header = `# My pack, keep this comment
format = 1
name = "Test"
version = "0.1.0"
minecraft = "1.21.1"

[loader]
name = "neoforge" # trailing comment
version = "21.1.200"

[mods]
# the mods
`

func codedErr(code model.Code) error {
	return &model.Error{Code: code, Message: "fake " + string(code), Hint: "", Entries: nil, Err: nil}
}

func makeJar(t *testing.T, modID, content string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	name, body := "META-INF/neoforge.mods.toml", "[[mods]]\nmodId = \""+modID+"\"\n"
	if modID == "" {
		name, body = "pack.mcmeta", "{}"
	}
	for _, f := range [][2]string{{name, body}, {"data.txt", content}} {
		out, err := w.Create(f[0])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := out.Write([]byte(f[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// fakePlatform is one platform held in memory.
type fakePlatform struct {
	source   model.Source
	mu       sync.Mutex
	projects map[string]platform.Project
	releases map[string][]platform.Release // newest first
	content  map[string][]byte             // by file ID
	down     error
}

func (f *fakePlatform) Name() model.Source { return f.source }

func (f *fakePlatform) Project(_ context.Context, ref string) (platform.Project, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down != nil {
		return platform.Project{}, f.down
	}
	for _, p := range f.projects {
		if p.ID == ref || p.Slug == ref {
			return p, nil
		}
	}
	return platform.Project{}, codedErr(model.CodeNotFound)
}

func (f *fakePlatform) Projects(_ context.Context, ids []string) (map[string]platform.Project, error) {
	out := map[string]platform.Project{}
	for _, id := range ids {
		if p, ok := f.projects[id]; ok {
			out[id] = p
		}
	}
	return out, nil
}

func (f *fakePlatform) Search(_ context.Context, q platform.Query) ([]platform.Project, error) {
	var out []platform.Project
	for _, p := range f.projects {
		if strings.Contains(p.Slug, q.Text) && p.Type == q.Type {
			out = append(out, p)
		}
	}
	return out, nil
}

func (f *fakePlatform) Releases(_ context.Context, id string, filter platform.Filter) ([]platform.Release, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []platform.Release
	for _, r := range f.releases[id] {
		if filter.Minecraft == "" || slices.Contains(r.Minecraft, filter.Minecraft) {
			out = append(out, r)
		}
	}
	return out, f.down
}

func (f *fakePlatform) Release(_ context.Context, project, file string) (platform.Release, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, rs := range f.releases {
		for _, r := range rs {
			if r.File.FileID == file && (project == "" || project == id) {
				return r, f.down
			}
		}
	}
	return platform.Release{}, codedErr(model.CodeNotFound)
}

func (f *fakePlatform) ByHash(_ context.Context, hashes []model.Hashes) (map[model.Hashes]platform.Release, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[model.Hashes]platform.Release{}
	for _, h := range hashes {
		for _, rs := range f.releases {
			for _, r := range rs {
				got := r.File.Hashes
				if h.SHA1 != "" && got.SHA1 == h.SHA1 || h.Fingerprint != 0 && got.Fingerprint == h.Fingerprint {
					out[h] = r
				}
			}
		}
	}
	return out, f.down
}

func (f *fakePlatform) Open(_ context.Context, ref model.FileRef) (io.ReadCloser, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	data, ok := f.content[ref.FileID]
	if !ok {
		return nil, codedErr(model.CodeNotFound)
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

// fakeModDex is the primary catalog.
type fakeModDex struct {
	w    *world
	ids  []catalog.Identity
	down bool
}

func (m *fakeModDex) Name() string { return "moddex" }

func (m *fakeModDex) Lookup(_ context.Context, ref catalog.Ref) (catalog.Identity, error) {
	if m.down {
		return catalog.Identity{}, codedErr(model.CodeNetwork)
	}
	for _, id := range m.ids {
		for _, s := range []model.Source{model.Modrinth, model.CurseForge} {
			if (ref.Source == "" || ref.Source == s) && id.ID(s) != "" && (ref.Value == id.ID(s) || ref.Value == id.Slug) {
				return id, nil
			}
		}
	}
	return catalog.Identity{}, codedErr(model.CodeNotFound)
}

func (m *fakeModDex) Search(context.Context, platform.Query) ([]catalog.Hit, error) {
	if m.down {
		return nil, codedErr(model.CodeNetwork)
	}
	return []catalog.Hit{{
		Identity: m.ids[0], Summary: "items", From: []string{"moddex"}, PageURL: "https://moddex.gg/x",
		Rating: &catalog.Rating{Score: 4.5, Count: 3, URL: "https://moddex.gg/x/reviews"},
	}}, nil
}

func (m *fakeModDex) Counterparts(ctx context.Context, id catalog.Identity, on model.Source, f platform.Filter) (catalog.Candidates, error) {
	if m.down {
		return catalog.Candidates{}, codedErr(model.CodeNetwork)
	}
	out := catalog.Candidates{Items: nil, Complete: true}
	releases, err := m.w.of(on).Releases(ctx, id.ID(on), f)
	for _, r := range releases {
		out.Items = append(out.Items, catalog.Candidate{File: r.File, Version: r.Version, Published: r.Published})
	}
	return out, err
}

func (m *fakeModDex) Info(_ context.Context, id catalog.Identity) (catalog.Info, error) {
	if m.down {
		return catalog.Info{}, codedErr(model.CodeNetwork)
	}
	var info catalog.Info
	info.Identity, info.ModDexAvailable = id, true
	if id.Slug == "jei" {
		info.Disclosures = []catalog.Disclosure{{Kind: "telemetry", Text: "sends usage data"}}
		info.Rating = &catalog.Rating{Score: 4, Count: 2, URL: "https://moddex.gg/jei"}
	}
	return info, nil
}

// world is a pack folder with fake services around it.
type world struct {
	t      *testing.T
	dir    string
	d      *Deps
	mr, cf *fakePlatform
	md     *fakeModDex
	files  map[string][]byte // served by URL path for url and GitHub downloads
	n      int
}

func (w *world) of(s model.Source) *fakePlatform {
	if s == model.CurseForge {
		return w.cf
	}
	return w.mr
}

type rewrite struct{ to *url.URL }

func (r rewrite) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.URL.Scheme, req.URL.Host, req.Host = r.to.Scheme, r.to.Host, ""
	return http.DefaultTransport.RoundTrip(req)
}

func newWorld(t *testing.T, manifest string) *world {
	t.Helper()
	mk := func(s model.Source) *fakePlatform {
		return &fakePlatform{source: s, mu: sync.Mutex{}, projects: map[string]platform.Project{}, releases: map[string][]platform.Release{}, content: map[string][]byte{}, down: nil}
	}
	w := &world{t: t, dir: t.TempDir(), d: nil, mr: mk(model.Modrinth), cf: mk(model.CurseForge), md: nil, files: map[string][]byte{}, n: 0}
	w.md = &fakeModDex{w: w, ids: nil, down: false}
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		data, ok := w.files[r.URL.Path]
		if !ok {
			http.NotFound(rw, r)
			return
		}
		_, _ = rw.Write(data)
	}))
	t.Cleanup(server.Close)
	to, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := httpx.New(httpx.Options{
		UserAgent: "test", Timeout: 0, Retries: -1, MaxRetryAfter: 0, PerMinute: 0, CacheDir: "",
		Transport: rewrite{to}, Sleep: nil, Now: nil,
	})
	platforms := map[model.Source]platform.Platform{model.Modrinth: w.mr, model.CurseForge: w.cf}
	var cfg userconfig.Config
	cfg.Concurrency = 4
	var d Deps
	d.Config, d.Platforms, d.files, d.cacheDir = cfg, platforms, client, t.TempDir()
	d.GitHub = github.New(client, "", "")
	w.d = &d
	w.restart()
	w.write("packdex.toml", []byte(manifest))
	return w
}

// restart gives the next command a fresh catalog, as a new run has.
func (w *world) restart() {
	w.d.Catalog = catalog.NewAuto(w.md, direct.New(w.d.Platforms, nil), catalog.AutoOptions{Mode: "", Timeout: 0, Sleep: nil})
}

func (w *world) write(name string, data []byte) {
	w.t.Helper()
	path := filepath.Join(w.dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) read(name string) string {
	w.t.Helper()
	data, err := os.ReadFile(filepath.Join(w.dir, name)) // #nosec G304 -- a file of the test pack
	if err != nil && !os.IsNotExist(err) {
		w.t.Fatal(err)
	}
	return string(data)
}

func (w *world) both() string { return w.read("packdex.toml") + "\x00" + w.read("packdex.lock") }

// project adds a project; IDs on Modrinth are 8 characters, on CurseForge
// decimal.
func (w *world) project(s model.Source, id, slug string, typ model.Type) {
	var p platform.Project
	p.Source, p.ID, p.Slug, p.Name, p.Type, p.Side, p.License = s, id, slug, slug, typ, model.SideBoth, "MIT"
	w.of(s).projects[id] = p
}

// release publishes a new newest release.
func (w *world) release(s model.Source, projectID, version string, data []byte, deps ...platform.Dependency) string {
	w.t.Helper()
	w.n++
	id := fmt.Sprintf("v%06da", w.n)
	if s == model.CurseForge {
		id = strconv.Itoa(1000 + w.n)
	}
	s1, s512 := sha1.Sum(data), sha512.Sum512(data) // #nosec G401 -- as published
	var f model.FileRef
	f.Source, f.ProjectID, f.FileID = s, projectID, id
	f.Filename, f.Size = w.of(s).projects[projectID].Slug+"-"+version+".jar", int64(len(data))
	f.Hashes = model.Hashes{SHA1: hex.EncodeToString(s1[:]), SHA512: hex.EncodeToString(s512[:]), Fingerprint: 0}
	if s == model.Modrinth {
		f.URL = "https://cdn.modrinth.com/" + id
	} else {
		f.Hashes.SHA512 = ""
	}
	var r platform.Release
	r.File, r.Version, r.Name, r.Channel = f, version, version, model.ChannelRelease
	r.Published = time.Date(2026, 1, 1, w.n, 0, 0, 0, time.UTC)
	r.Minecraft, r.Loaders, r.Dependencies = []string{"1.21.1"}, []string{"neoforge"}, deps
	p := w.of(s)
	p.releases[projectID] = append([]platform.Release{r}, p.releases[projectID]...)
	p.content[id] = data
	return id
}

const (
	mrJEI, mrWay, mrBalm, mrShade = "AAAAAAAA", "BBBBBBBB", "CCCCCCCC", "DDDDDDDD"
	cfBalm, cfOnly, cfJEI         = "31", "32", "33"
)

func requires(id string) platform.Dependency {
	return platform.Dependency{Kind: platform.DependencyRequired, ProjectID: id, VersionID: ""}
}

// standard has jei (both platforms), waystones needing balm (both), a shader
// and a CurseForge-only mod needing CurseForge's balm.
func standard(t *testing.T) *world {
	t.Helper()
	w := newWorld(t, header)
	w.project(model.Modrinth, mrJEI, "jei", model.TypeMod)
	w.project(model.Modrinth, mrWay, "waystones", model.TypeMod)
	w.project(model.Modrinth, mrBalm, "balm", model.TypeMod)
	w.project(model.Modrinth, mrShade, "shade", model.TypeShader)
	w.project(model.CurseForge, cfJEI, "jei", model.TypeMod)
	w.project(model.CurseForge, cfBalm, "balm-cf", model.TypeMod)
	w.project(model.CurseForge, cfOnly, "cfonly", model.TypeMod)
	jei, balm := makeJar(t, "jei", "1"), makeJar(t, "balm", "1")
	w.release(model.Modrinth, mrJEI, "1.0", jei)
	w.release(model.CurseForge, cfJEI, "1.0", jei)
	w.release(model.Modrinth, mrBalm, "1.0", balm)
	w.release(model.CurseForge, cfBalm, "1.0", balm)
	w.release(model.Modrinth, mrWay, "1.0", makeJar(t, "waystones", "1"), requires(mrBalm))
	w.release(model.Modrinth, mrShade, "1.0", makeJar(t, "", "shader"))
	w.release(model.CurseForge, cfOnly, "1.0", makeJar(t, "cfonly", "1"), requires(cfBalm))
	id := func(slug, mr, cf string) catalog.Identity {
		return catalog.Identity{ModDexID: int64(len(w.md.ids) + 1), ModrinthID: mr, CurseForgeID: cf, Slug: slug, Name: slug, Type: model.TypeMod}
	}
	for _, x := range [][3]string{{"jei", mrJEI, cfJEI}, {"waystones", mrWay, ""}, {"balm", mrBalm, cfBalm}, {"cfonly", "", cfOnly}} {
		w.md.ids = append(w.md.ids, id(x[0], x[1], x[2]))
	}
	return w
}

func (w *world) add(refs ...string) AddResult {
	w.t.Helper()
	var o AddOptions
	o.Refs = refs
	res, _, err := w.d.Add(context.Background(), w.dir, o)
	if err != nil {
		w.t.Fatalf("add %v: %v", refs, err)
	}
	return res
}

func (w *world) pack() *Pack {
	w.t.Helper()
	p, err := OpenPack(w.dir)
	if err != nil {
		w.t.Fatal(err)
	}
	if err := p.CheckLock(); err != nil {
		w.t.Fatal(err)
	}
	return p
}

func wantCode(t *testing.T, err error, code model.Code) {
	t.Helper()
	if model.CodeOf(err) != code || err == nil {
		t.Fatalf("error = %v (%s), want %s", err, model.CodeOf(err), code)
	}
}
