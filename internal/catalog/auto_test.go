package catalog_test

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rigerc/packdex/internal/catalog"
	"github.com/rigerc/packdex/internal/catalog/direct"
	"github.com/rigerc/packdex/internal/catalog/moddex"
	"github.com/rigerc/packdex/internal/httpx"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

// stub is the platform behind the direct catalog.
type stub struct {
	platform.Platform
	source model.Source
	id     string
}

func (s stub) Project(context.Context, string) (platform.Project, error) {
	return platform.Project{
		Source: s.source, ID: s.id, Slug: "sodium", Name: "Sodium", Summary: "direct", Type: "", Side: "",
		License: "", PageURL: "", Downloads: 0, Archived: false, Distribution: nil,
		IconURL: "", Categories: nil,
	}, nil
}

func (s stub) Search(ctx context.Context, _ platform.Query) ([]platform.Project, error) {
	p, err := s.Project(ctx, "")
	return []platform.Project{p}, err
}

func (s stub) Releases(context.Context, string, platform.Filter) ([]platform.Release, error) {
	var r platform.Release
	r.File.FileID = "direct"
	return []platform.Release{r}, nil
}

func directCatalog() *direct.Catalog {
	return direct.New(map[model.Source]platform.Platform{
		model.Modrinth:   stub{Platform: nil, source: model.Modrinth, id: "AANobbMI"},
		model.CurseForge: stub{Platform: nil, source: model.CurseForge, id: "394468"},
	}, nil)
}

type server struct {
	requests atomic.Int32
	handler  http.HandlerFunc
}

func (s *server) start(t *testing.T) *moddex.Client {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.requests.Add(1)
		s.handler(w, r)
	}))
	t.Cleanup(ts.Close)
	return moddex.New(httpx.New(httpx.Options{
		UserAgent: "packdex/test", Timeout: time.Minute, Retries: -1, MaxRetryAfter: 0, PerMinute: 0,
		CacheDir: "", Transport: nil, Sleep: nil, Now: nil,
	}), ts.URL, "")
}

// up serves the recorded responses.
func up(t *testing.T) http.HandlerFunc {
	t.Helper()
	read := func(name string) []byte {
		body, err := fs.ReadFile(os.DirFS("moddex/testdata"), name)
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
	lookup, project, search := read("lookup.json"), read("project.json"), read("search.json")
	files := []byte(strings.Replace(string(read("files.json")), `"last_page":13`, `"last_page":1`, 1))
	return func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/api/v2/lookup"):
			_, _ = w.Write(lookup)
		case r.URL.Path == "/api/v2/projects":
			_, _ = w.Write(search)
		case strings.HasSuffix(r.URL.Path, "/files"):
			_, _ = w.Write(files)
		default:
			_, _ = w.Write(project)
		}
	}
}

func status(code int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body))
	}
}

// observed is which catalog answered each method.
type observed struct{ lookup, search, files, info bool }

// use calls every method and reports whether ModDex answered each.
func use(t *testing.T, c catalog.Catalog) observed {
	t.Helper()
	ctx := context.Background()
	id, err := c.Lookup(ctx, catalog.Ref{Source: model.Modrinth, Value: "sodium", Type: model.TypeMod})
	if err != nil || id.ModrinthID != "AANobbMI" {
		t.Fatalf("Lookup = %+v, %v", id, err)
	}
	hits, err := c.Search(ctx, platform.Query{Text: "sodium", Type: model.TypeMod, Minecraft: "", Loader: "", Limit: 0})
	if err != nil || len(hits) == 0 {
		t.Fatalf("Search = %+v, %v", hits, err)
	}
	full := catalog.Identity{ModDexID: 22259, ModrinthID: "AANobbMI", CurseForgeID: "394468", Slug: "sodium", Name: "Sodium", Type: model.TypeMod}
	found, err := c.Counterparts(ctx, full, model.CurseForge, platform.Filter{Minecraft: "1.21.1", Loaders: []string{"neoforge"}})
	if err != nil || !found.Complete || len(found.Items) == 0 {
		t.Fatalf("Counterparts = %+v, %v", found, err)
	}
	info, err := c.Info(ctx, full)
	if err != nil {
		t.Fatalf("Info: %v", err)
	}
	return observed{
		lookup: id.ModDexID != 0,
		search: hits[0].From[0] == "moddex",
		files:  found.Items[0].File.FileID != "direct",
		info:   info.ModDexAvailable,
	}
}

// The same calls must succeed whatever state ModDex is in (task 2.3).
func TestSuite(t *testing.T) {
	all := observed{lookup: true, search: true, files: true, info: true}
	none := observed{lookup: false, search: false, files: false, info: false}
	tests := []struct {
		name     string
		handler  func(*testing.T) http.HandlerFunc
		timeout  time.Duration
		want     observed
		degraded bool
		requests int32 // 0: not checked
	}{
		{"up", up, time.Minute, all, false, 4},
		{"down", nil, time.Minute, none, true, 0},
		{"slow", func(*testing.T) http.HandlerFunc {
			return func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }
		}, 50 * time.Millisecond, none, true, 0},
		{"limited", fixed(429, `{"code":"rate_limited","message":"m"}`), time.Minute, none, true, 4},
		{"unavailable", fixed(503, `{"code":"service_unavailable","message":"m"}`), time.Minute, none, true, 2},
		{"forbidden", fixed(403, `<html>`), time.Minute, none, true, 2},
		{"retired", fixed(410, `{"code":"api_version_retired","message":"m"}`), time.Minute, none, true, 2},
		{"malformed", fixed(200, `{"data":`), time.Minute, none, true, 2},
		{"not found", fixed(404, `{"code":"not_found","message":"m"}`), time.Minute, none, false, 4},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fake := &server{requests: atomic.Int32{}, handler: nil}
			if tc.handler != nil {
				fake.handler = tc.handler(t)
			}
			primary := fake.start(t)
			if tc.handler == nil {
				closed := httptest.NewServer(http.NotFoundHandler())
				closed.Close()
				primary = moddex.New(httpx.New(httpx.Options{
					UserAgent: "packdex/test", Timeout: time.Minute, Retries: -1, MaxRetryAfter: 0, PerMinute: 0,
					CacheDir: "", Transport: nil, Sleep: nil, Now: nil,
				}), closed.URL, "")
			}
			auto := catalog.NewAuto(primary, directCatalog(), catalog.AutoOptions{Mode: "", Timeout: tc.timeout, Sleep: nil})
			if got := use(t, auto); got != tc.want {
				t.Errorf("answered by ModDex = %+v, want %+v", got, tc.want)
			}
			warnings := auto.Warnings()
			if auto.Degraded() != tc.degraded || len(warnings) != map[bool]int{true: 1, false: 0}[tc.degraded] {
				t.Errorf("degraded %v, warnings %+v", auto.Degraded(), warnings)
			}
			if tc.degraded && warnings[0].Code != catalog.CodeCatalogUnavailable {
				t.Errorf("code = %s", warnings[0].Code)
			}
			if tc.requests != 0 && fake.requests.Load() != tc.requests {
				t.Errorf("requests = %d, want %d", fake.requests.Load(), tc.requests)
			}
		})
	}
}

func fixed(code int, body string) func(*testing.T) http.HandlerFunc {
	return func(*testing.T) http.HandlerFunc { return status(code, body) }
}

func ref() catalog.Ref {
	return catalog.Ref{Source: model.Modrinth, Value: "sodium", Type: ""}
}

func start(t *testing.T, mode catalog.Mode, handler http.HandlerFunc, waits *[]time.Duration) (*catalog.Auto, *server) {
	t.Helper()
	fake := &server{requests: atomic.Int32{}, handler: handler}
	options := catalog.AutoOptions{Mode: mode, Timeout: time.Minute, Sleep: func(ctx context.Context, d time.Duration) error {
		if waits != nil {
			*waits = append(*waits, d)
		}
		return ctx.Err()
	}}
	return catalog.NewAuto(fake.start(t), directCatalog(), options), fake
}

// sequence answers the nth request with the nth handler, then the last one.
func sequence(handlers ...http.HandlerFunc) http.HandlerFunc {
	var n atomic.Int32
	return func(w http.ResponseWriter, r *http.Request) {
		handlers[min(int(n.Add(1)), len(handlers))-1](w, r)
	}
}

func limited(after string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", after)
		status(429, `{"code":"rate_limited"}`)(w, r)
	}
}

func TestRetryAfter(t *testing.T) {
	tests := []struct {
		name     string
		handler  func(*testing.T) http.HandlerFunc
		waits    int
		moddex   bool
		degraded bool
	}{
		{"short is waited for", func(t *testing.T) http.HandlerFunc { return sequence(limited("10"), up(t)) }, 1, true, false},
		{"long falls back", func(*testing.T) http.HandlerFunc { return limited("11") }, 0, false, true},
		{"waits only once", func(*testing.T) http.HandlerFunc { return limited("1") }, 1, false, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var waits []time.Duration
			auto, _ := start(t, catalog.ModeAuto, tc.handler(t), &waits)
			id, err := auto.Lookup(context.Background(), ref())
			if err != nil || (id.ModDexID != 0) != tc.moddex || len(waits) != tc.waits || auto.Degraded() != tc.degraded {
				t.Fatalf("id %+v, err %v, waits %v, degraded %v", id, err, waits, auto.Degraded())
			}
		})
	}
}

func TestBreakerCountsConsecutiveOutagesOnly(t *testing.T) {
	outage := status(500, "")
	missing := status(404, `{"code":"not_found"}`)
	auto, fake := start(t, catalog.ModeAuto, sequence(outage, missing, outage, up(t), outage, outage, up(t)), nil)
	for range 9 {
		if _, err := auto.Lookup(context.Background(), ref()); err != nil {
			t.Fatal(err)
		}
	}
	if fake.requests.Load() != 6 || !auto.Degraded() || len(auto.Warnings()) != 1 {
		t.Fatalf("requests = %d, warnings %+v", fake.requests.Load(), auto.Warnings())
	}
}

func TestPacksSkipModDex(t *testing.T) {
	auto, fake := start(t, catalog.ModeAuto, status(500, ""), nil)
	_, err := auto.Search(context.Background(), platform.Query{Text: "faithful", Type: model.TypeResourcePack, Minecraft: "", Loader: "", Limit: 0})
	if err != nil || fake.requests.Load() != 0 || auto.Degraded() {
		t.Fatalf("err %v, requests %d", err, fake.requests.Load())
	}
}

func TestUserErrorsDoNotFallBack(t *testing.T) {
	for code, want := range map[string]model.Code{
		"ambiguous": model.CodeAmbiguous, "conflict": model.CodeConflict, "validation_failed": model.CodeUsage,
	} {
		auto, _ := start(t, catalog.ModeAuto, status(422, `{"code":"`+code+`"}`), nil)
		if _, err := auto.Lookup(context.Background(), ref()); model.CodeOf(err) != want || auto.Degraded() {
			t.Errorf("%s: err = %v, degraded %v", code, err, auto.Degraded())
		}
	}
}

func TestModDexModeFails(t *testing.T) {
	auto, _ := start(t, catalog.ModeModDex, status(503, `{"code":"service_unavailable"}`), nil)
	for range 3 {
		_, err := auto.Lookup(context.Background(), ref())
		var service *catalog.ServiceError
		if !errors.As(err, &service) || model.CodeOf(err) != model.CodePlatform {
			t.Fatalf("err = %v", err)
		}
	}
	if auto.Degraded() || auto.Name() != "moddex" {
		t.Fatal("moddex mode degraded")
	}

	slow := &server{requests: atomic.Int32{}, handler: func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }}
	auto = catalog.NewAuto(slow.start(t), directCatalog(), catalog.AutoOptions{Mode: catalog.ModeModDex, Timeout: 20 * time.Millisecond, Sleep: nil})
	if _, err := auto.Lookup(context.Background(), ref()); model.CodeOf(err) != model.CodeNetwork {
		t.Fatalf("slow: %v", err)
	}
}

func TestDirectModeNeverAsksModDex(t *testing.T) {
	auto := catalog.NewAuto(nil, directCatalog(), catalog.AutoOptions{Mode: catalog.ModeDirect, Timeout: 0, Sleep: nil})
	got := use(t, auto)
	if got != (observed{lookup: false, search: false, files: false, info: false}) || auto.Degraded() || len(auto.Warnings()) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestCancellationIsNotAnOutage(t *testing.T) {
	var cancel context.CancelFunc
	handler := func(_ http.ResponseWriter, r *http.Request) {
		cancel()
		<-r.Context().Done()
	}
	auto, fake := start(t, catalog.ModeAuto, handler, nil)
	for range 3 {
		ctx, stop := context.WithCancel(context.Background())
		cancel = stop
		_, err := auto.Lookup(ctx, ref())
		stop()
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v", err)
		}
	}
	if fake.requests.Load() != 3 || auto.Degraded() {
		t.Fatalf("requests %d, degraded %v", fake.requests.Load(), auto.Degraded())
	}
}

func TestPartialListPrefersCompleteFallback(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") != "1" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"platform":"curseforge","curseforge_file_id":"5"}],"meta":{"last_page":2}}`))
	}
	auto, _ := start(t, catalog.ModeAuto, handler, nil)
	id := catalog.Identity{ModDexID: 1, ModrinthID: "", CurseForgeID: "394468", Slug: "s", Name: "s", Type: model.TypeMod}
	var f platform.Filter
	got, err := auto.Counterparts(context.Background(), id, model.CurseForge, f)
	if err != nil || !got.Complete || got.Items[0].File.FileID != "direct" {
		t.Fatalf("got %+v, %v", got, err)
	}
	auto, _ = start(t, catalog.ModeModDex, handler, nil)
	got, err = auto.Counterparts(context.Background(), id, model.CurseForge, f)
	if err != nil || got.Complete || got.Items[0].File.FileID != "5" {
		t.Fatalf("moddex mode: %+v, %v", got, err)
	}
}

func TestConcurrentUse(t *testing.T) {
	auto, _ := start(t, catalog.ModeAuto, status(503, ""), nil)
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			if _, err := auto.Lookup(context.Background(), ref()); err != nil {
				t.Error(err)
			}
			_ = auto.Degraded()
			_ = auto.Warnings()
		})
	}
	wg.Wait()
	if len(auto.Warnings()) != 1 {
		t.Fatalf("warnings = %+v", auto.Warnings())
	}
}

func TestTimeoutIsReportedOnce(t *testing.T) {
	hang := func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }
	fake := &server{requests: atomic.Int32{}, handler: hang}
	auto := catalog.NewAuto(fake.start(t), directCatalog(), catalog.AutoOptions{Mode: catalog.ModeAuto, Timeout: 10 * time.Millisecond, Sleep: nil})
	if _, err := auto.Lookup(context.Background(), ref()); err != nil {
		t.Fatal(err)
	}
	warnings := auto.Warnings()
	if len(warnings) != 1 || strings.Count(warnings[0].Message, context.DeadlineExceeded.Error()) != 1 {
		t.Fatalf("warnings = %+v", warnings)
	}
}

// While ModDex refuses for asking too often, asking again only prolongs it.
func TestLimitIsWaitedOutWithoutAsking(t *testing.T) {
	for _, token := range []bool{false, true} {
		fake := &server{requests: atomic.Int32{}, handler: sequence(limited("50"), up(t))}
		now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
		auto := catalog.NewAuto(fake.start(t), directCatalog(), catalog.AutoOptions{
			Mode: catalog.ModeAuto, Timeout: 0, Sleep: nil, Now: func() time.Time { return now }, HasToken: token,
		})
		lookup := func(moddex bool, requests int32) {
			t.Helper()
			id, err := auto.Lookup(t.Context(), ref())
			if err != nil || (id.ModDexID != 0) != moddex || fake.requests.Load() != requests {
				t.Fatalf("%+v, %v after %d requests, want %d", id, err, fake.requests.Load(), requests)
			}
		}
		lookup(false, 1)
		now = now.Add(49 * time.Second)
		lookup(false, 1)
		now = now.Add(2 * time.Second)
		lookup(true, 2)
		warnings := auto.Warnings()
		if len(warnings) != 1 || !strings.Contains(warnings[0].Message, "packdex pair") ||
			strings.Contains(warnings[0].Message, "moddex_token") == token {
			t.Errorf("token %v: %+v", token, warnings)
		}
	}
}
