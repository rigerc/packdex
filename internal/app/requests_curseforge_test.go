package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/rigerc/packdex/internal/jar"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/userconfig"
)

// countedCurseForge is a CurseForge that counts the API requests it gets. Mod i
// has the project ID 1000+i and one file, 5000+i. What is asked of Modrinth is
// answered with nothing and not counted.
type countedCurseForge struct {
	t       *testing.T
	jars    [][]byte
	prints  []uint32
	server  *httptest.Server
	mu      sync.Mutex
	paths   []string
	blocked bool
}

func newCountedCurseForge(t *testing.T, n int) *countedCurseForge {
	t.Helper()
	c := &countedCurseForge{t: t, jars: nil, prints: nil, server: nil, mu: sync.Mutex{}, paths: nil, blocked: false}
	for i := range n {
		data := makeJar(t, fmt.Sprintf("mod%d", i), "1")
		hashes, _, err := jar.HashAll(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		c.jars, c.prints = append(c.jars, data), append(c.prints, hashes.Fingerprint)
	}
	c.server = httptest.NewServer(c)
	t.Cleanup(c.server.Close)
	return c
}

func (c *countedCurseForge) mod(i int) string {
	return fmt.Sprintf(`{"id":%d,"gameId":432,"classId":6,"name":"Mod %d","slug":"mod-%d","allowModDistribution":true}`, 1000+i, i, i)
}

func (c *countedCurseForge) file(i int) string {
	return fmt.Sprintf(`{"id":%d,"gameId":432,"modId":%d,"isAvailable":true,"displayName":"mod%d.jar","fileName":"mod%d.jar","releaseType":1,`+
		`"fileDate":"2026-01-01T00:00:00Z","fileLength":%d,"downloadUrl":"%s/jars/%d","gameVersions":["1.21.1","NeoForge"],"fileFingerprint":%d}`,
		5000+i, 1000+i, i, i, len(c.jars[i]), c.server.URL, i, c.prints[i])
}

func (c *countedCurseForge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if number, ok := strings.CutPrefix(r.URL.Path, "/jars/"); ok {
		i, _ := strconv.Atoi(number)
		_, _ = w.Write(c.jars[i])
		return
	}
	path, ok := strings.CutPrefix(r.URL.Path, "/v1/")
	if !ok { // Modrinth
		out := "{}"
		if r.Method == http.MethodGet {
			out = "[]"
		}
		_, _ = w.Write([]byte(out))
		return
	}
	c.mu.Lock()
	c.paths = append(c.paths, path)
	blocked := c.blocked
	c.mu.Unlock()
	if blocked {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte("<H1>403 ERROR</H1>Request blocked."))
		return
	}
	var body struct {
		Mods   []int    `json:"modIds"`
		Files  []int    `json:"fileIds"`
		Prints []uint32 `json:"fingerprints"`
	}
	if r.Method == http.MethodPost {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			c.t.Error(err)
		}
	}
	list := func(ids []int, from int, one func(int) string) string {
		var out []string
		for _, id := range ids {
			if i := id - from; i >= 0 && i < len(c.jars) {
				out = append(out, one(i))
			}
		}
		return strings.Join(out, ",")
	}
	parts, out := strings.Split(path, "/"), ""
	id := 0
	if len(parts) > 1 {
		id, _ = strconv.Atoi(parts[1])
	}
	switch {
	case path == "mods":
		out = "[" + list(body.Mods, 1000, c.mod) + "]"
	case path == "mods/files":
		out = "[" + list(body.Files, 5000, c.file) + "]"
	case path == "fingerprints/432":
		var found []string
		for i, fingerprint := range c.prints {
			for _, asked := range body.Prints {
				if asked == fingerprint {
					found = append(found, `{"file":`+c.file(i)+`}`)
				}
			}
		}
		out = `{"exactMatches":[` + strings.Join(found, ",") + `]}`
	case len(parts) == 2:
		out = list([]int{id}, 1000, c.mod)
	case len(parts) == 3:
		_, _ = fmt.Fprintf(w, `{"data":[%s],"pagination":{"totalCount":1}}`, list([]int{id}, 1000, c.file))
		return
	case len(parts) == 4:
		out = list([]int{id}, 1000, c.file)
	}
	if out == "" {
		http.NotFound(w, r)
		return
	}
	_, _ = w.Write([]byte(`{"data":` + out + `}`))
}

// take returns the requests since the last call.
func (c *countedCurseForge) take() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := c.paths
	c.paths = nil
	return out
}

func (c *countedCurseForge) block() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.blocked = true
}

// deps returns what a new run of packdex has.
func (c *countedCurseForge) deps(cache string) *Deps {
	c.t.Helper()
	to, err := url.Parse(c.server.URL)
	if err != nil {
		c.t.Fatal(err)
	}
	var cfg userconfig.Config
	cfg.CacheDir, cfg.Catalog, cfg.Concurrency = cache, "direct", 8
	cfg.Credentials.CurseForgeAPIKey = "key"
	d, err := NewDeps("test", cfg, "", Endpoints{Modrinth: c.server.URL + "/v2", CurseForge: c.server.URL, Transport: rewrite{to}})
	if err != nil {
		c.t.Fatal(err)
	}
	return d
}

// zip writes a CurseForge pack that lists every mod.
func (c *countedCurseForge) zip(path string) {
	c.t.Helper()
	var files []string
	for i := range c.jars {
		files = append(files, fmt.Sprintf(`{"projectID":%d,"fileID":%d,"required":true}`, 1000+i, 5000+i))
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	w, err := z.Create("manifest.json")
	if err != nil {
		c.t.Fatal(err)
	}
	if _, err := fmt.Fprintf(w, `{"minecraft":{"version":"1.21.1","modLoaders":[{"id":"neoforge-21.1.200","primary":true}]},`+
		`"manifestType":"minecraftModpack","manifestVersion":1,"name":"Pack","version":"1","author":"a","files":[%s],"overrides":"overrides"}`,
		strings.Join(files, ",")); err != nil {
		c.t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		c.t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		c.t.Fatal(err)
	}
}

// CurseForge blocks a key that asks too often, so a pack must not need one or
// more requests for each file.
func TestCurseForgeRequestCounts(t *testing.T) {
	t.Parallel()
	const n = 60
	c := newCountedCurseForge(t, n)
	root, cache := t.TempDir(), t.TempDir()
	source, dir := filepath.Join(root, "pack.zip"), filepath.Join(root, "pack")
	c.zip(source)
	ctx := context.Background()
	installed := func(to string) error {
		mods, err := os.ReadDir(filepath.Join(to, "mods"))
		if err == nil && len(mods) != n {
			t.Errorf("%d mods installed, want %d", len(mods), n)
		}
		return err
	}
	for _, step := range []struct {
		name  string
		cache string
		most  int
		run   func(d *Deps) error
	}{
		// The files and the projects.
		{"import", cache, 2, func(d *Deps) error {
			res, _, err := d.Import(ctx, ImportRequest{Source: source, To: dir, WorkDir: root})
			if res.Mods != n {
				t.Errorf("imported %d mods, want %d", res.Mods, n)
			}
			return err
		}},
		{"install", t.TempDir(), 2, func(d *Deps) error {
			to := filepath.Join(root, "game")
			if _, _, err := d.Install(ctx, InstallRequest{WorkDir: root, Source: dir, To: to}); err != nil {
				return err
			}
			return installed(to)
		}},
		{"install from the cache", cache, 0, func(d *Deps) error {
			to := filepath.Join(root, "game2")
			if _, _, err := d.Install(ctx, InstallRequest{WorkDir: root, Source: dir, To: to}); err != nil {
				return err
			}
			return installed(to)
		}},
		{"audit", cache, 2, func(d *Deps) error { _, _, err := d.Audit(ctx, dir, false); return err }},
		// One list of files for each project, since CurseForge has no bulk form.
		{"update", cache, n + 3, func(d *Deps) error { _, _, err := d.Update(ctx, dir, nil, true, false); return err }},
	} {
		if err := step.run(c.deps(step.cache)); err != nil && model.CodeOf(err) != model.CodeUpdatesFound {
			t.Fatalf("%s: %v", step.name, err)
		}
		if got := c.take(); len(got) > step.most {
			t.Errorf("%s took %d requests, want at most %d: %v ...", step.name, len(got), step.most, got[:min(len(got), 10)])
		}
	}

	// A block ends the asking, and is not mistaken for a bad key.
	c.block()
	_, _, err := c.deps(t.TempDir()).Install(ctx, InstallRequest{WorkDir: root, Source: dir, To: filepath.Join(root, "game3")})
	if model.CodeOf(err) != model.CodeRateLimited {
		t.Errorf("a blocked install: %v", err)
	}
	if got := c.take(); len(got) != 1 {
		t.Errorf("%d requests after a block, want only the refused one: %v", len(got), got)
	}
}
