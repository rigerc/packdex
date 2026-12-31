package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
	"github.com/rigerc/packdex/internal/userconfig"
)

// sessionWorld is a Session against one server for all services, with a clock
// that only the test moves.
type sessionWorld struct {
	s     *Session
	mu    sync.Mutex
	now   time.Time
	paths []string
}

func newSessionWorld(t *testing.T, handler http.Handler) *sessionWorld {
	t.Helper()
	w := &sessionWorld{s: nil, mu: sync.Mutex{}, now: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC), paths: nil}
	server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		w.mu.Lock()
		w.paths = append(w.paths, r.URL.Path)
		w.mu.Unlock()
		handler.ServeHTTP(out, r)
	}))
	t.Cleanup(server.Close)
	to, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	w.s = NewSession("test", "", Endpoints{ModDex: server.URL, Modrinth: server.URL + "/v2", CurseForge: server.URL, Transport: rewrite{to}})
	w.s.now = func() time.Time {
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.now
	}
	return w
}

func (w *sessionWorld) pass(d time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.now = w.now.Add(d)
}

// take counts the requests with the prefix since the last call, and forgets all.
func (w *sessionWorld) take(prefix string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := len(slices.DeleteFunc(w.paths, func(p string) bool { return !strings.HasPrefix(p, prefix) }))
	w.paths = nil
	return n
}

func (w *sessionWorld) deps(t *testing.T, edit func(*userconfig.Config)) *Deps {
	t.Helper()
	var cfg userconfig.Config
	cfg.CacheDir, cfg.Catalog, cfg.Concurrency = t.TempDir(), "auto", 8
	if edit != nil {
		edit(&cfg)
	}
	d, err := w.s.Deps(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// noResults answers every search with nothing.
func noResults(w http.ResponseWriter, r *http.Request) {
	switch {
	case strings.HasPrefix(r.URL.Path, "/api/v2/"):
		_, _ = w.Write([]byte(`{"data":[]}`))
	case strings.HasPrefix(r.URL.Path, "/v1/"):
		_, _ = w.Write([]byte(`{"data":[]}`))
	default:
		_, _ = w.Write([]byte(`{"hits":[]}`))
	}
}

func TestSessionDepsInParallel(t *testing.T) {
	t.Parallel()
	w := newSessionWorld(t, http.HandlerFunc(noResults))
	dir := t.TempDir()
	var group sync.WaitGroup
	for i := range 8 {
		group.Go(func() {
			var cfg userconfig.Config
			cfg.CacheDir, cfg.Catalog, cfg.Concurrency = dir, []string{"auto", "direct"}[i%2], 4
			cfg.Credentials.CurseForgeAPIKey = []string{"one", "two"}[i/4]
			d, err := w.s.Deps(cfg)
			if err != nil {
				t.Error(err)
				return
			}
			for range 3 {
				if _, err := d.Search(context.Background(), dir, SearchOptions{Query: "sodium", Type: "", Limit: 5}); err != nil {
					t.Error(err)
				}
			}
		})
	}
	group.Wait()
}

func TestSessionDepsSeeNewVersions(t *testing.T) {
	t.Parallel()
	const id = "M0000000"
	m := &countedModrinth{t: t, minecraft: "1.21.1", jars: map[string][]byte{id: makeJar(t, "a", "1")},
		versions: map[string][]served{id: {{prefix: "V", number: "1.0", channel: "release", loader: "neoforge", date: "2026-01-01"}}}}
	w := newSessionWorld(t, m)
	cache := t.TempDir()
	shared := func(cfg *userconfig.Config) { cfg.CacheDir = cache }
	newest := func(d *Deps) string {
		t.Helper()
		releases, err := d.Platforms[model.Modrinth].Releases(context.Background(), id, platform.Filter{Minecraft: "1.21.1", Loaders: []string{"neoforge"}})
		if err != nil || len(releases) == 0 {
			t.Fatalf("releases = %v, %v", releases, err)
		}
		return releases[0].Version
	}
	first := w.deps(t, shared)
	if got := newest(first); got != "1.0" {
		t.Fatalf("newest = %s", got)
	}
	m.versions[id] = append([]served{{prefix: "W", number: "2.0", channel: "release", loader: "neoforge", date: "2026-01-02"}}, m.versions[id]...)
	if got := newest(w.deps(t, shared)); got != "2.0" {
		t.Fatalf("a second Deps sees %s, want 2.0", got)
	}
}

func TestSessionSharesCurseForgeBlock(t *testing.T) {
	t.Parallel()
	c := newCountedCurseForge(t, 1)
	w := newSessionWorld(t, c)
	key := func(value string) func(*userconfig.Config) {
		return func(cfg *userconfig.Config) { cfg.Credentials.CurseForgeAPIKey = value }
	}
	ask := func(d *Deps) model.Code {
		t.Helper()
		_, err := d.CurseForge.Project(context.Background(), "1000")
		if err != nil {
			return model.CodeOf(err)
		}
		return ""
	}
	expect := func(step string, d *Deps, code model.Code, requests int) {
		t.Helper()
		got := ask(d)
		if n := w.take("/v1/"); got != code || n != requests {
			t.Errorf("%s: code %q with %d requests, want %q with %d", step, got, n, code, requests)
		}
	}
	other := w.deps(t, key("first"))
	c.block()
	expect("refused", w.deps(t, key("first")), model.CodeRateLimited, 1)
	c.mu.Lock()
	c.blocked = false
	c.mu.Unlock()
	expect("made before the block", other, model.CodeRateLimited, 0)
	expect("another key", w.deps(t, key("second")), "", 1)
	w.pass(5*time.Minute - time.Second)
	expect("still blocked", w.deps(t, key("first")), model.CodeRateLimited, 0)
	w.pass(time.Second)
	expect("after the block", w.deps(t, key("first")), "", 1)
}

func TestSessionSharesModDexWait(t *testing.T) {
	t.Parallel()
	w := newSessionWorld(t, http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/v2/") {
			out.Header().Set("Retry-After", "600")
			out.WriteHeader(http.StatusTooManyRequests)
			return
		}
		noResults(out, r)
	}))
	search := func(step, token string, requests int) {
		t.Helper()
		d := w.deps(t, func(cfg *userconfig.Config) { cfg.Credentials.ModDexToken = token })
		if _, err := d.Search(context.Background(), t.TempDir(), SearchOptions{Query: "sodium", Type: "", Limit: 0}); err != nil {
			t.Fatal(err)
		}
		if n := w.take("/api/v2/"); n != requests || !d.Catalog.Degraded() {
			t.Errorf("%s: %d requests, degraded %v; want %d requests, degraded", step, n, d.Catalog.Degraded(), requests)
		}
	}
	search("refused", "", 1)
	search("waiting", "", 0)
	search("another token", "token", 1)
	w.pass(10 * time.Minute)
	search("after the wait", "", 1)
}
