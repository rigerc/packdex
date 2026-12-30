package app

import (
	"context"
	"crypto/sha1" //nolint:gosec // Modrinth serves SHA-1 hashes
	"crypto/sha512"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/userconfig"
)

// served is a version of a mod. Its ID is prefix and the project ID without
// its first letter.
type served struct{ prefix, number, channel, loader, date string }

// countedModrinth is a Modrinth that counts the API requests it gets. Like the
// real one it sends no caching headers.
type countedModrinth struct {
	t         *testing.T
	minecraft string
	jars      map[string][]byte   // by project ID
	versions  map[string][]served // by project ID, newest first
	noUpdates bool                // refuses to find updates in bulk
	mu        sync.Mutex
	paths     []string
}

func (m *countedModrinth) project(id string) string {
	var versions []string
	for _, v := range m.versions[id] {
		versions = append(versions, `"`+v.prefix+id[1:]+`"`)
	}
	return fmt.Sprintf(`{"id":%q,"slug":%q,"project_type":"mod","title":%q,"updated":%q,"versions":[%s],"client_side":"required",`+
		`"server_side":"required","loaders":["neoforge"],"license":{"id":"MIT"}}`,
		id, strings.ToLower(id), id, m.versions[id][0].date, strings.Join(versions, ","))
}

func (m *countedModrinth) version(id string, v served) string {
	jar := m.jars[id]
	return fmt.Sprintf(`{"id":%q,"project_id":%q,"name":%q,"version_number":%q,"version_type":%q,`+
		`"date_published":"%sT00:00:00Z","game_versions":[%q],"loaders":[%q],"dependencies":[],`+
		`"files":[{"hashes":{"sha1":"%x","sha512":"%x"},"url":"https://cdn.modrinth.com/data/%s/%s.jar","filename":"%s.jar","primary":true,"size":%d}]}`,
		v.prefix+id[1:], id, id, v.number, v.channel, v.date, m.minecraft, v.loader,
		sha1.Sum(jar), sha512.Sum512(jar), id, id, id, len(jar)) //nolint:gosec // see the import
}

// byID finds a version by its ID, "" when there is none.
func (m *countedModrinth) byID(id string) string {
	project := "M" + id[1:]
	for _, v := range m.versions[project] {
		if v.prefix == id[:1] {
			return m.version(project, v)
		}
	}
	return ""
}

// list returns the versions that match, newest first. An empty list is any.
func (m *countedModrinth) list(id string, loaders, types []string) []string {
	out := []string{}
	for _, v := range m.versions[id] {
		if (len(loaders) == 0 || slices.Contains(loaders, v.loader)) && (len(types) == 0 || slices.Contains(types, v.channel)) {
			out = append(out, m.version(id, v))
		}
	}
	return out
}

// updates is POST /version_files/update_many.
func (m *countedModrinth) updates(r *http.Request) string {
	var body struct {
		Hashes  []string `json:"hashes"`
		Loaders []string `json:"loaders"`
		Types   []string `json:"version_types"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		m.t.Error(err)
	}
	var found []string
	for id, jar := range m.jars {
		hash := fmt.Sprintf("%x", sha512.Sum512(jar))
		if list := m.list(id, body.Loaders, body.Types); slices.Contains(body.Hashes, hash) && len(list) > 0 {
			found = append(found, fmt.Sprintf("%q:[%s]", hash, list[0]))
		}
	}
	return "{" + strings.Join(found, ",") + "}"
}

func (m *countedModrinth) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if id, ok := strings.CutPrefix(r.URL.Path, "/data/"); ok {
		id, _, _ = strings.Cut(id, "/")
		_, _ = w.Write(m.jars[id])
		return
	}
	m.mu.Lock()
	m.paths = append(m.paths, r.URL.Path)
	m.mu.Unlock()
	param := func(name string) (values []string) {
		if list := r.URL.Query().Get(name); list != "" {
			if err := json.Unmarshal([]byte(list), &values); err != nil {
				m.t.Error(err)
			}
		}
		return values
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v2/"), "/")
	id := ""
	if len(parts) > 1 {
		id = strings.ToUpper(parts[1])
	}
	known := func(id string) bool { return len(m.versions[id]) > 0 }
	out := ""
	switch {
	case parts[0] == "projects":
		var found []string
		for _, id := range param("ids") {
			if id = strings.ToUpper(id); known(id) {
				found = append(found, m.project(id))
			}
		}
		out = "[" + strings.Join(found, ",") + "]"
	case parts[0] == "versions":
		var found []string
		for _, id := range param("ids") {
			if v := m.byID(id); v != "" {
				found = append(found, v)
			}
		}
		out = "[" + strings.Join(found, ",") + "]"
	case r.URL.Path == "/v2/version_files/update_many" && !m.noUpdates:
		out = m.updates(r)
	case parts[0] == "version" && len(parts) == 2:
		out = m.byID(id)
	case parts[0] == "project" && len(parts) == 2 && known(id):
		out = m.project(id)
	case parts[0] == "project" && len(parts) == 3 && known(id):
		out = "[" + strings.Join(m.list(id, param("loaders"), nil), ",") + "]"
	case parts[0] == "project" && len(parts) == 4:
		out = m.byID(parts[3])
	}
	if out == "" {
		http.NotFound(w, r)
		return
	}
	_, _ = w.Write([]byte(out))
}

// take returns the requests since the last call.
func (m *countedModrinth) take() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := m.paths
	m.paths = nil
	return out
}

// deps returns what a new run of packdex has. Without ModDex every lookup goes to
// Modrinth.
func (m *countedModrinth) deps(cache string) *Deps {
	m.t.Helper()
	server := httptest.NewServer(m)
	m.t.Cleanup(server.Close)
	to, err := url.Parse(server.URL)
	if err != nil {
		m.t.Fatal(err)
	}
	var cfg userconfig.Config
	cfg.CacheDir, cfg.Catalog, cfg.Concurrency = cache, "direct", 8
	d, err := NewDeps("test", cfg, "", Endpoints{Modrinth: server.URL + "/v2", Transport: rewrite{to}})
	if err != nil {
		m.t.Fatal(err)
	}
	return d
}

// Modrinth allows 300 requests a minute, so a pack of this size must not need
// one or more for each mod.
func TestModrinthRequestCounts(t *testing.T) {
	t.Parallel()
	const n = 120
	first := served{prefix: "V", number: "1.0", channel: "release", loader: "neoforge", date: "2026-01-01"}
	second := served{prefix: "W", number: "2.0", channel: "release", loader: "neoforge", date: "2026-01-02"}
	m := &countedModrinth{t: t, minecraft: "1.21.1", jars: map[string][]byte{}, versions: map[string][]served{}}
	manifest := header
	for i := range n + 1 {
		id := fmt.Sprintf("M%07d", i)
		m.jars[id], m.versions[id] = makeJar(t, strings.ToLower(id), "1"), []served{first}
		if i < n {
			manifest += strings.ToLower(id) + " = {}\n"
		}
	}
	dir, cache := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "packdex.toml"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, step := range []struct {
		name string
		most int
		run  func(d *Deps) error
	}{
		// The projects, a file of each and the newest files, all in bulk.
		{"first update", 5, func(d *Deps) error { _, _, err := d.Update(ctx, dir, nil, false, false); return err }},
		// The projects and the newest files, both in bulk.
		{"update again", 3, func(d *Deps) error { _, _, err := d.Update(ctx, dir, nil, true, false); return err }},
		{"add one", 4, func(d *Deps) error { _, _, err := d.Add(ctx, dir, AddOptions{Refs: []string{"m0000120"}}); return err }},
		{"audit", 4, func(d *Deps) error { _, _, err := d.Audit(ctx, dir, false); return err }},
		// A release made since is found at once, and without the lists of versions.
		{"update after a release", 5, func(d *Deps) error {
			for id := range m.versions {
				m.versions[id] = []served{second, first}
			}
			res, _, err := d.Update(ctx, dir, nil, true, false)
			if len(res.Changes) != n+1 {
				t.Errorf("%d changes after a release, want %d", len(res.Changes), n+1)
			}
			return err
		}},
	} {
		d := m.deps(cache)
		if err := step.run(d); err != nil && model.CodeOf(err) != model.CodeUpdatesFound {
			t.Fatalf("%s: %v", step.name, err)
		}
		if got := m.take(); len(got) > step.most {
			t.Errorf("%s took %d requests, want at most %d: %v ...", step.name, len(got), step.most, got[:min(len(got), 10)])
		}
	}
}

// Finding updates in bulk must choose the very files that the lists of versions
// give.
func TestBulkUpdatesChooseTheSame(t *testing.T) {
	t.Parallel()
	const old, mid, late = "2026-01-01", "2026-01-02", "2026-01-03"
	mods := []struct {
		settings string // in packdex.toml
		versions []served
		want     map[string]string // version by Minecraft version
	}{
		{"{}", []served{{"W", "2", "release", "neoforge", mid}, {"V", "1", "release", "neoforge", old}}, map[string]string{"1.21.1": "2", "1.20.1": "2"}},
		{"{}", []served{{"W", "2-beta", "beta", "neoforge", mid}, {"V", "1", "release", "neoforge", old}}, map[string]string{"1.21.1": "1", "1.20.1": "1"}},
		{`{ channel = "beta" }`, []served{{"X", "3-alpha", "alpha", "neoforge", late}, {"W", "2-beta", "beta", "neoforge", mid}, {"V", "1", "release", "neoforge", old}}, map[string]string{"1.21.1": "2-beta", "1.20.1": "2-beta"}},
		{`{ channel = "alpha" }`, []served{{"X", "3", "release", "neoforge", late}, {"W", "2-alpha", "alpha", "neoforge", mid}, {"V", "1", "release", "neoforge", old}}, map[string]string{"1.21.1": "3", "1.20.1": "3"}},
		// Minecraft 1.20.1 also takes Forge files, but NeoForge's come first.
		{"{}", []served{{"X", "3-forge", "release", "forge", late}, {"W", "2", "release", "neoforge", mid}, {"V", "1", "release", "neoforge", old}}, map[string]string{"1.21.1": "2", "1.20.1": "2"}},
		{"{}", []served{{"X", "3-forge", "release", "forge", late}, {"W", "2-beta", "beta", "neoforge", mid}, {"V", "1", "release", "neoforge", old}}, map[string]string{"1.21.1": "1", "1.20.1": "1"}},
	}
	for minecraft, loader := range map[string]string{"1.21.1": "21.1.200", "1.20.1": "47.1.106"} {
		t.Run(minecraft, func(t *testing.T) {
			m := &countedModrinth{t: t, minecraft: minecraft, jars: map[string][]byte{}, versions: map[string][]served{}}
			manifest := strings.NewReplacer("1.21.1", minecraft, "21.1.200", loader).Replace(header)
			for i, mod := range mods {
				id := fmt.Sprintf("M%07d", i)
				m.jars[id] = makeJar(t, strings.ToLower(id), "1")
				m.versions[id] = mod.versions[len(mod.versions)-1:]
				manifest += strings.ToLower(id) + " = " + mod.settings + "\n"
			}
			dir, ctx := t.TempDir(), context.Background()
			write := func(name string, data []byte) {
				if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			read := func() []byte {
				data, err := os.ReadFile(filepath.Join(dir, "packdex.lock")) //nolint:gosec // test file
				if err != nil {
					t.Fatal(err)
				}
				return data
			}
			update := func() []byte {
				if _, _, err := m.deps(t.TempDir()).Update(ctx, dir, nil, false, false); err != nil {
					t.Fatal(err)
				}
				return read()
			}
			write("packdex.toml", []byte(manifest))
			before := update()
			for i, mod := range mods {
				m.versions[fmt.Sprintf("M%07d", i)] = mod.versions
			}

			m.take()
			bulk := update()
			for _, path := range m.take() {
				if strings.HasSuffix(path, "/version") {
					t.Errorf("asked for a list of versions: %s", path)
				}
			}
			pack, err := OpenPack(dir)
			if err != nil {
				t.Fatal(err)
			}
			for i, mod := range mods {
				if got := pack.Lock.Entries[fmt.Sprintf("m%07d", i)].Version; got != mod.want[minecraft] {
					t.Errorf("mod %d is at %s, want %s", i, got, mod.want[minecraft])
				}
			}

			m.noUpdates = true
			write("packdex.lock", before)
			if lists := update(); string(lists) != string(bulk) {
				t.Errorf("the lists of versions choose differently:\n%s\nbulk:\n%s", lists, bulk)
			}

			// The same for mods that are new to the pack.
			if err := os.Remove(filepath.Join(dir, "packdex.lock")); err != nil {
				t.Fatal(err)
			}
			if fresh := update(); string(fresh) != string(bulk) {
				t.Errorf("new entries, from the lists:\n%s\nwant:\n%s", fresh, bulk)
			}
			m.noUpdates = false
			if err := os.Remove(filepath.Join(dir, "packdex.lock")); err != nil {
				t.Fatal(err)
			}
			m.take()
			if fresh := update(); string(fresh) != string(bulk) {
				t.Errorf("new entries, in bulk:\n%s\nwant:\n%s", fresh, bulk)
			}
			for _, path := range m.take() {
				if strings.HasSuffix(path, "/version") {
					t.Errorf("asked for the list of a new mod: %s", path)
				}
			}
		})
	}
}

func TestAddManyInBulk(t *testing.T) {
	t.Parallel()
	const n = 120
	m := &countedModrinth{t: t, minecraft: "1.21.1", jars: map[string][]byte{}, versions: map[string][]served{}}
	var refs []string
	for i := range n {
		id := fmt.Sprintf("M%07d", i)
		m.jars[id] = makeJar(t, strings.ToLower(id), "1")
		m.versions[id] = []served{{"V", "1", "release", "neoforge", "2026-01-01"}}
		// By slug, with and without a platform, and by ID.
		refs = append(refs, []string{strings.ToLower(id), "mr:" + strings.ToLower(id), "mr:" + id}[i%3])
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "packdex.toml"), []byte(header), 0o600); err != nil {
		t.Fatal(err)
	}
	res, _, err := m.deps(t.TempDir()).Add(context.Background(), dir, AddOptions{Refs: refs})
	if err != nil || len(res.Entries) != n {
		t.Fatalf("added %d: %v", len(res.Entries), err)
	}
	if got := m.take(); len(got) > 5 {
		t.Errorf("%d requests: %v ...", len(got), got[:10])
	}
}
