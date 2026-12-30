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
	"strings"
	"sync"
	"testing"

	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/userconfig"
)

// countedModrinth is a Modrinth with n mods, m0 to m<n-1>, that counts the API
// requests it gets. Like the real one it sends no caching headers.
type countedModrinth struct {
	t       *testing.T
	jars    map[string][]byte // by project ID
	mu      sync.Mutex
	paths   []string
	updated string
	number  string // the version number of every mod
}

func (m *countedModrinth) project(id string) string {
	return fmt.Sprintf(`{"id":%q,"slug":%q,"project_type":"mod","title":%q,"updated":%q,"client_side":"required",`+
		`"server_side":"required","loaders":["neoforge"],"license":{"id":"MIT"}}`, id, strings.ToLower(id), id, m.updated)
}

func (m *countedModrinth) version(id string) string {
	jar := m.jars[id]
	return fmt.Sprintf(`{"id":%q,"project_id":%q,"name":%q,"version_number":%q,"version_type":"release",`+
		`"date_published":"2026-01-01T00:00:00Z","game_versions":["1.21.1"],"loaders":["neoforge"],"dependencies":[],`+
		`"files":[{"hashes":{"sha1":"%x","sha512":"%x"},"url":"https://cdn.modrinth.com/data/%s/%s.jar","filename":"%s.jar","primary":true,"size":%d}]}`,
		m.prefix()+id[1:], id, id, m.number, sha1.Sum(jar), sha512.Sum512(jar), id, id, id, len(jar)) //nolint:gosec // see the import
}

// prefix starts the version IDs; a new version number has new IDs.
func (m *countedModrinth) prefix() string {
	if m.number == "1.0" {
		return "V"
	}
	return "W"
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
	var ids []string
	if list := r.URL.Query().Get("ids"); list != "" {
		if err := json.Unmarshal([]byte(list), &ids); err != nil {
			m.t.Error(err)
		}
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v2/"), "/")
	known := func(id string) bool { _, ok := m.jars[id]; return ok }
	var out string
	switch {
	case parts[0] == "projects" || parts[0] == "versions":
		var found []string
		for _, id := range ids {
			if id = strings.ToUpper(id); parts[0] == "projects" && known(id) {
				found = append(found, m.project(id))
			} else if id, ok := strings.CutPrefix(id, "V"); ok && known("M"+id) {
				found = append(found, m.version("M"+id))
			}
		}
		out = "[" + strings.Join(found, ",") + "]"
	case parts[0] == "version" && len(parts) == 2 && known("M"+strings.TrimPrefix(parts[1], "V")):
		out = m.version("M" + strings.TrimPrefix(parts[1], "V"))
	case parts[0] == "project" && known(strings.ToUpper(parts[1])):
		switch id := strings.ToUpper(parts[1]); len(parts) {
		case 2:
			out = m.project(id)
		case 3:
			out = "[" + m.version(id) + "]"
		default:
			out = m.version(id)
		}
	default:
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

// Modrinth allows 300 requests a minute, so a pack of this size must not need
// one or more for each mod. Without ModDex every lookup goes to Modrinth.
func TestModrinthRequestCounts(t *testing.T) {
	t.Parallel()
	const n = 120
	m := &countedModrinth{t: t, jars: map[string][]byte{}, mu: sync.Mutex{}, paths: nil, updated: "2026-01-01T00:00:00Z", number: "1.0"}
	manifest := header
	for i := range n + 1 {
		id := fmt.Sprintf("M%07d", i)
		m.jars[id] = makeJar(t, strings.ToLower(id), "1")
		if i < n {
			manifest += strings.ToLower(id) + " = {}\n"
		}
	}
	server := httptest.NewServer(m)
	t.Cleanup(server.Close)
	to, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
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
		// One list of versions for each mod, and the projects in bulk.
		{"first update", n + 2, func(d *Deps) error { _, _, err := d.Update(ctx, dir, nil, false, false); return err }},
		{"update again", 2, func(d *Deps) error { _, _, err := d.Update(ctx, dir, nil, true, false); return err }},
		{"add one", 4, func(d *Deps) error { _, _, err := d.Add(ctx, dir, AddOptions{Refs: []string{"m0000120"}}); return err }},
		{"audit", 4, func(d *Deps) error { _, _, err := d.Audit(ctx, dir, false); return err }},
		// A release made since is found at once, although the lists were cached.
		{"update after a release", n + 5, func(d *Deps) error {
			m.updated, m.number = "2026-01-02T00:00:00Z", "2.0"
			res, _, err := d.Update(ctx, dir, nil, true, false)
			if len(res.Changes) != n+1 {
				t.Errorf("%d changes after a release, want %d", len(res.Changes), n+1)
			}
			return err
		}},
	} {
		var cfg userconfig.Config
		cfg.CacheDir, cfg.Catalog, cfg.Concurrency = cache, "direct", 8
		d, err := NewDeps("test", cfg, "", Endpoints{Modrinth: server.URL + "/v2", Transport: rewrite{to}})
		if err != nil {
			t.Fatal(err)
		}
		if err := step.run(d); err != nil && model.CodeOf(err) != model.CodeUpdatesFound {
			t.Fatalf("%s: %v", step.name, err)
		}
		if got := m.take(); len(got) > step.most {
			t.Errorf("%s took %d requests, want at most %d: %v ...", step.name, len(got), step.most, got[:min(len(got), 10)])
		}
	}
}
