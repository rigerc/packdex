package app

import (
	"context"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
	"github.com/rigerc/packdex/internal/userconfig"
)

// siteWorld has three locked mods: one on Modrinth, one only on CurseForge, and
// one that Modrinth no longer shows.
func siteWorld(t *testing.T) *world {
	t.Helper()
	w := newWorld(t, header+"create = {}\njei = { source = \"curseforge\" }\ngone = {}\n")
	entry := func(source model.Source, id, name string) lock.Entry {
		var f model.FileRef
		f.Source, f.ProjectID, f.FileID, f.Filename, f.Size = source, id, "1", "secret-"+name+".jar", 1
		f.Hashes.SHA1, f.Hashes.SHA512 = strings.Repeat("a", 40), strings.Repeat("b", 128)
		if source == model.Modrinth {
			f.FileID, f.URL = "VVVVVVVV", "https://cdn.modrinth.com/data/"+id+"/versions/VVVVVVVV/"+f.Filename
		}
		var e lock.Entry
		e.Type, e.Name, e.Version, e.Side, e.Source, e.Pairing = model.TypeMod, name, "1", model.SideBoth, source, model.PairNone
		e.Files, e.Dependencies = map[model.Source]model.FileRef{source: f}, []string{}
		return e
	}
	p, err := OpenPack(w.dir)
	if err != nil {
		t.Fatal(err)
	}
	l := &lock.Lock{Minecraft: p.Manifest.Minecraft, Loader: p.Manifest.Loader, Entries: map[string]lock.Entry{
		"create": entry(model.Modrinth, "CCCCCCCC", "Create"), "jei": entry(model.CurseForge, "238222", "jei"),
		"gone": entry(model.Modrinth, "GGGGGGGG", "Gone"),
	}}
	for key, e := range l.Entries {
		request := p.Manifest.Mods[key].Request
		e.Request = &request
		l.Entries[key] = e
	}
	data, err := lock.Encode(l)
	if err != nil {
		t.Fatal(err)
	}
	w.write(lock.Filename, data)
	w.write("files/common/config/rules.toml", []byte("# secret comment\nrule = '<b>'\n"))
	w.write("files/client/kubejs/x.js", []byte("secret script"))
	var create platform.Project
	create.ID, create.Slug, create.Name, create.Type, create.Summary = "CCCCCCCC", "create", "Create", model.TypeMod, "Cogs & belts"
	create.PageURL, create.IconURL = "https://modrinth.com/mod/create", "https://cdn.modrinth.com/create.webp"
	create.Categories = []string{"technology"}
	w.mr.projects["CCCCCCCC"] = create
	w.d.public = w.mr
	return w
}

func snapshot(t *testing.T, dir string) string {
	t.Helper()
	var out strings.Builder
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path) // #nosec G304 G122 -- a file of the test
		out.WriteString(path + "\x00" + string(data) + "\x00")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestSite(t *testing.T) {
	w := siteWorld(t)
	before := snapshot(t, w.dir)
	request := SiteRequest{WorkDir: filepath.Join(w.dir, "files"), Packs: nil, Output: "", Progress: nil}
	got, warnings, err := w.d.Site(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(w.dir, "website")
	want := SitePage{Name: "Test", Path: filepath.Join(dir, "index.html"), Projects: 3}
	if got.Output != dir || !slices.Equal(got.Pages, []SitePage{want}) {
		t.Fatalf("result = %+v", got)
	}
	if len(warnings) != 1 || warnings[0].Code != WarnDetailsMissing || !slices.Equal(warnings[0].Entries, []string{"gone"}) {
		t.Fatalf("warnings = %+v", warnings)
	}
	data, err := os.ReadFile(want.Path)
	if err != nil {
		t.Fatal(err)
	}
	page := string(data)
	for _, part := range []string{"Cogs &amp; belts", "https://cdn.modrinth.com/create.webp", "Technology", "rules.toml", "rule = &#39;&lt;b&gt;&#39;", "x.js", "https://www.curseforge.com/projects/238222"} {
		if !strings.Contains(page, part) {
			t.Errorf("the page lacks %s", part)
		}
	}
	if strings.Contains(page, "secret") {
		t.Error("the page shows a jar name, a comment or the content of a script")
	}
	first := snapshot(t, dir)
	if _, _, err := w.d.Site(context.Background(), request); err != nil || snapshot(t, dir) != first {
		t.Fatalf("a second build differs: %v", err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if snapshot(t, w.dir) != before {
		t.Fatal("the pack changed")
	}
}

func TestSiteOutput(t *testing.T) {
	w := siteWorld(t)
	elsewhere := t.TempDir()
	run := func(output string, packs ...string) error {
		_, _, err := w.d.Site(context.Background(), SiteRequest{WorkDir: elsewhere, Packs: packs, Output: output, Progress: nil})
		return err
	}
	if err := run("public", w.dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(elsewhere, "public", "index.html")); err != nil {
		t.Fatal(err)
	}
	for _, output := range []string{w.dir, filepath.Join(w.dir, "files", "common"), filepath.Dir(w.dir)} {
		if err := run(output, w.dir); model.CodeOf(err) != model.CodeUsage {
			t.Errorf("--output %s: %v", output, err)
		}
	}
	if err := run(""); model.CodeOf(err) != model.CodePackNotFound {
		t.Errorf("no pack: %v", err)
	}
	if err := os.Symlink(elsewhere, filepath.Join(w.dir, "website")); err != nil {
		t.Skip("no symlinks here")
	}
	if err := run("", w.dir); model.CodeOf(err) != model.CodeUnsafePath {
		t.Errorf("website is a link: %v", err)
	}
}

func TestSiteFailures(t *testing.T) {
	w := siteWorld(t)
	run := func() ([]model.Warning, error) {
		_, warnings, err := w.d.Site(context.Background(), SiteRequest{WorkDir: w.dir, Packs: nil, Output: "", Progress: nil})
		return warnings, err
	}
	// Without ModDex and CurseForge the page is still written.
	w.md.down, w.cf.down = true, codedErr(model.CodeNetwork)
	if warnings, err := run(); err != nil || !slices.Equal(warnings[0].Entries, []string{"gone", "jei"}) {
		t.Fatalf("catalog down: %+v, %v", warnings, err)
	}
	w.d.public = failingProjects{w.mr}
	if _, err := run(); model.CodeOf(err) != model.CodeNetwork {
		t.Fatalf("Modrinth down: %v", err)
	}
	w.write("files/common/mods/link", nil)
	w.write("packdex.toml", []byte(header+"other = {}\n"))
	if _, err := run(); model.CodeOf(err) != model.CodeLockStale {
		t.Fatalf("stale: %v", err)
	}
}

type failingProjects struct{ platform.Platform }

func (failingProjects) Projects(context.Context, []string) (map[string]platform.Project, error) {
	return nil, codedErr(model.CodeNetwork)
}

// A token can read private projects, which must not end up on a public page.
func TestSiteAsksWithoutTheToken(t *testing.T) {
	asked := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = true
		if r.Header.Get("Authorization") != "" {
			t.Error("the token was sent")
		}
		_, _ = w.Write([]byte("[]"))
	}))
	t.Cleanup(server.Close)
	var cfg userconfig.Config
	cfg.CacheDir, cfg.Credentials.ModrinthToken = t.TempDir(), "secret"
	d, err := NewDeps("test", cfg, "", Endpoints{ModDex: server.URL, Modrinth: server.URL, CurseForge: server.URL, GitHub: server.URL, NeoForge: server.URL, Transport: nil})
	if err != nil {
		t.Fatal(err)
	}
	var f model.FileRef
	f.Source, f.ProjectID = model.Modrinth, "CCCCCCCC"
	var e lock.Entry
	e.Source, e.Files = model.Modrinth, map[model.Source]model.FileRef{model.Modrinth: f}
	l := &lock.Lock{Minecraft: "", Loader: model.Loader{Name: "", Version: ""}, Entries: map[string]lock.Entry{"create": e}}
	if _, _, err := d.siteDetails(context.Background(), l, nil); err != nil || !asked {
		t.Fatalf("asked = %v, %v", asked, err)
	}
}

// A project that Modrinth hides must not be described by its Modrinth ID.
func TestSiteDoesNotDescribeHiddenProjects(t *testing.T) {
	w := siteWorld(t)
	var hidden platform.Project
	hidden.ID, hidden.Summary = "GGGGGGGG", "private words"
	w.mr.projects["GGGGGGGG"] = hidden
	w.d.public = failingNone{w.mr}
	w.md.down = true
	var e lock.Entry
	e.Name, e.Source = "Gone", model.Modrinth
	var a, b model.FileRef
	a.ProjectID, b.ProjectID = "GGGGGGGG", "77"
	e.Files = map[model.Source]model.FileRef{model.Modrinth: a, model.CurseForge: b}
	l := &lock.Lock{Minecraft: "", Loader: model.Loader{Name: "", Version: ""}, Entries: map[string]lock.Entry{"gone": e}}
	details, _, err := w.d.siteDetails(context.Background(), l, nil)
	if err != nil || strings.Contains(details["gone"].Description, "private") {
		t.Fatalf("details = %+v, %v", details, err)
	}
}

type failingNone struct{ platform.Platform }

func (failingNone) Projects(context.Context, []string) (map[string]platform.Project, error) {
	return map[string]platform.Project{}, nil
}

func TestSiteOfSeveralPacks(t *testing.T) {
	w := siteWorld(t)
	second, work := t.TempDir(), t.TempDir()
	copyPack := func(version string) {
		t.Helper()
		for _, name := range []string{"packdex.toml", "packdex.lock"} {
			data, err := os.ReadFile(filepath.Join(w.dir, name)) // #nosec G304 -- a file of the test
			if err != nil {
				t.Fatal(err)
			}
			data = []byte(strings.Replace(string(data), `version = "0.1.0"`, `version = "`+version+`"`, 1))
			if err := os.WriteFile(filepath.Join(second, name), data, 0o600); err != nil { // #nosec G703 -- a file of the test
				t.Fatal(err)
			}
		}
	}
	copyPack("0.2.0")
	request := SiteRequest{WorkDir: work, Packs: []string{w.dir, second}, Output: "", Progress: nil}
	if _, _, err := w.d.Site(context.Background(), request); model.CodeOf(err) != model.CodeUsage || !strings.Contains(err.Error(), "folder") {
		t.Fatalf("no --output: %v", err)
	}
	request.Output = "ours"
	got, warnings, err := w.d.Site(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(work, "ours")
	if got.Front != filepath.Join(dir, "index.html") || len(got.Pages) != 2 || got.Pages[0].Path != filepath.Join(dir, "test", "index.html") ||
		got.Pages[1].Path != filepath.Join(dir, "test-0-2-0", "index.html") {
		t.Fatalf("result = %+v", got)
	}
	if len(warnings) != 2 || !strings.HasPrefix(warnings[1].Message, "Test: ") {
		t.Fatalf("warnings = %+v", warnings)
	}
	copyPack("0.1.0")
	request.Packs = append(request.Packs, second)
	if _, _, err := w.d.Site(context.Background(), request); model.CodeOf(err) != model.CodeConflict {
		t.Fatalf("one pack three times: %v", err)
	}
	request.Packs = []string{w.dir, filepath.Join(work, "none")}
	if _, _, err := w.d.Site(context.Background(), request); model.CodeOf(err) != model.CodePackNotFound || !strings.Contains(err.Error(), "none") {
		t.Fatalf("missing pack: %v", err)
	}
	if err := os.WriteFile(filepath.Join(second, "packdex.toml"), []byte(header+"new = {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	request.Packs = []string{w.dir, second}
	if _, _, err := w.d.Site(context.Background(), request); model.CodeOf(err) != model.CodeLockStale || !strings.Contains(err.Error(), second) {
		t.Fatalf("stale pack: %v", err)
	}
}
