package moddex_test

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rigerc/packdex/internal/catalog"
	"github.com/rigerc/packdex/internal/catalog/moddex"
	"github.com/rigerc/packdex/internal/httpx"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

func client(t *testing.T, token string, handler http.HandlerFunc) *moddex.Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	c := moddex.New(httpx.New(httpx.Options{
		UserAgent: "packdex/test", Timeout: time.Minute, Retries: -1, MaxRetryAfter: 0, PerMinute: 0,
		CacheDir: "", Transport: nil, Sleep: nil, Now: nil,
	}), server.URL+"/", token)
	c.Version = "1.2.3"
	return c
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	body, err := fs.ReadFile(os.DirFS("testdata"), name)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

// serve answers path with body and fails the test on any other path.
func serve(t *testing.T, path string, body []byte, check func(*http.Request)) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path {
			t.Errorf("path = %s, want %s", r.URL.Path, path)
			http.NotFound(w, r)
			return
		}
		if check != nil {
			check(r)
		}
		_, _ = w.Write(body)
	}
}

func refuse(t *testing.T) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
		http.NotFound(w, r)
	}
}

func sodium() catalog.Identity {
	return catalog.Identity{
		ModDexID: 22259, ModrinthID: "AANobbMI", CurseForgeID: "394468",
		Slug: "sodium", Name: "Sodium", Type: model.TypeMod,
	}
}

func TestLookup(t *testing.T) {
	c := client(t, "", serve(t, "/api/v2/lookup/modrinth/sodium", fixture(t, "lookup.json"), func(r *http.Request) {
		if r.URL.Query().Get("type") != "mod" || r.Header.Get("X-Client") != "packdex/1.2.3" || r.Header.Get("Authorization") != "" {
			t.Errorf("request = %s %v", r.URL.RawQuery, r.Header)
		}
	}))
	got, err := c.Lookup(context.Background(), catalog.Ref{Source: model.Modrinth, Value: "sodium", Type: ""})
	if err != nil || got != sodium() {
		t.Fatalf("Lookup = %+v, %v", got, err)
	}
}

func TestLookupBareValue(t *testing.T) {
	for value, want := range map[string]string{
		"sodium": "curseforge_slug=sodium&modrinth_slug=sodium&type=mod",
		"394468": "curseforge_id=394468&type=mod",
	} {
		c := client(t, "", serve(t, "/api/v2/lookup", fixture(t, "lookup.json"), func(r *http.Request) {
			if r.URL.RawQuery != want {
				t.Errorf("query = %s, want %s", r.URL.RawQuery, want)
			}
		}))
		if _, err := c.Lookup(context.Background(), catalog.Ref{Source: "", Value: value, Type: model.TypeMod}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestNoRequestForWhatModDexLacks(t *testing.T) {
	c := client(t, "", refuse(t))
	ctx := context.Background()
	for _, kind := range []model.Type{model.TypeResourcePack, model.TypeShader} {
		id := catalog.Identity{ModDexID: 0, ModrinthID: "x", CurseForgeID: "", Slug: "x", Name: "x", Type: kind}
		_, lookupErr := c.Lookup(ctx, catalog.Ref{Source: model.Modrinth, Value: "x", Type: kind})
		_, searchErr := c.Search(ctx, platform.Query{Text: "faithful", Type: kind, Minecraft: "", Loader: "", Limit: 0})
		_, infoErr := c.Info(ctx, id)
		_, filesErr := c.Counterparts(ctx, id, model.CurseForge, platform.Filter{Minecraft: "", Loaders: nil})
		for _, err := range []error{lookupErr, searchErr, infoErr, filesErr} {
			if model.CodeOf(err) != model.CodeNotFound {
				t.Errorf("%s: err = %v", kind, err)
			}
		}
	}
	_, shortErr := c.Search(ctx, platform.Query{Text: "ab", Type: "", Minecraft: "", Loader: "", Limit: 0})
	_, githubErr := c.Lookup(ctx, catalog.Ref{Source: model.GitHub, Value: "a/b", Type: ""})
	if model.CodeOf(shortErr) != model.CodeNotFound || model.CodeOf(githubErr) != model.CodeNotFound {
		t.Errorf("errors = %v, %v", shortErr, githubErr)
	}
}

// Error bodies are written from the OpenAPI document except not_found, which is
// recorded.
func TestErrorCodes(t *testing.T) {
	tests := []struct {
		status int
		body   string
		api    string
		want   model.Code
	}{
		{404, string(fixture(t, "notfound.json")), "not_found", model.CodeNotFound},
		{409, `{"code":"conflict","message":"m","matches":{"modrinth_id":1}}`, "conflict", model.CodeConflict},
		{422, `{"code":"ambiguous","message":"m","candidates":[{"id":1,"slug":"a","type":"mod"},{"id":2,"slug":"a","type":"modpack"}]}`, "ambiguous", model.CodeAmbiguous},
		{422, `{"code":"validation_failed","message":"m","errors":{"q":["x"]}}`, "validation_failed", model.CodeUsage},
		{410, `{"code":"api_version_retired","message":"m"}`, "api_version_retired", model.CodePlatform},
		{503, `{"code":"service_unavailable","message":"m"}`, "service_unavailable", model.CodePlatform},
		{429, `{"code":"rate_limited","message":"m"}`, "rate_limited", model.CodeRateLimited},
		{403, `<html>blocked</html>`, "", model.CodeUnauthorized},
		{500, ``, "", model.CodePlatform},
	}
	for _, tc := range tests {
		c := client(t, "", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(tc.body))
		})
		_, err := c.Lookup(context.Background(), catalog.Ref{Source: model.Modrinth, Value: "a", Type: ""})
		var service *catalog.ServiceError
		if model.CodeOf(err) != tc.want || !errors.As(err, &service) {
			t.Errorf("%d: err = %v, code %s", tc.status, err, model.CodeOf(err))
			continue
		}
		if service.APICode != tc.api || service.Status != tc.status || service.RetryAfter != 7*time.Second {
			t.Errorf("%d: service = %+v", tc.status, service)
		}
		if tc.api == "ambiguous" && len(service.Candidates) != 2 {
			t.Errorf("candidates = %+v", service.Candidates)
		}
	}
}

func TestBareConflictIsAmbiguous(t *testing.T) {
	c := client(t, "", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"code":"conflict","message":"m"}`))
	})
	_, err := c.Lookup(context.Background(), catalog.Ref{Source: "", Value: "a", Type: ""})
	if model.CodeOf(err) != model.CodeAmbiguous {
		t.Fatalf("err = %v", err)
	}
}

func TestMalformedAndEmptyResponses(t *testing.T) {
	for _, body := range []string{"<html>", `{"data":null}`} {
		c := client(t, "", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) })
		_, err := c.Lookup(context.Background(), catalog.Ref{Source: model.Modrinth, Value: "a", Type: ""})
		if model.CodeOf(err) != model.CodePlatform {
			t.Errorf("%s: err = %v", body, err)
		}
	}
}

func TestRejectedTokenIsDroppedAndReportedOnce(t *testing.T) {
	var requests, withToken atomic.Int32
	body := fixture(t, "lookup.json")
	c := client(t, "secret-token", func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("Authorization") != "" {
			withToken.Add(1)
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"token_expired"}`))
			return
		}
		_, _ = w.Write(body)
	})
	if len(c.Warnings()) != 0 {
		t.Fatal("warning before any request")
	}
	for range 2 {
		if _, err := c.Lookup(context.Background(), catalog.Ref{Source: model.Modrinth, Value: "sodium", Type: ""}); err != nil {
			t.Fatal(err)
		}
	}
	warnings := c.Warnings()
	if requests.Load() != 3 || withToken.Load() != 1 || len(warnings) != 1 || warnings[0].Code != model.CodeUnauthorized {
		t.Fatalf("requests %d, with token %d, warnings %+v", requests.Load(), withToken.Load(), warnings)
	}
	if strings.Contains(warnings[0].Message, "secret") {
		t.Fatal("warning leaks the token")
	}
}

func TestUnauthorizedWithoutTokenIsNotRetried(t *testing.T) {
	var requests atomic.Int32
	c := client(t, "", func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
	})
	_, err := c.Lookup(context.Background(), catalog.Ref{Source: model.Modrinth, Value: "a", Type: ""})
	if model.CodeOf(err) != model.CodeUnauthorized || requests.Load() != 1 {
		t.Fatalf("err = %v after %d requests", err, requests.Load())
	}
}

func TestLookupBatch(t *testing.T) {
	c := client(t, "", serve(t, "/api/v2/lookup/batch", fixture(t, "batch.json"), func(r *http.Request) {
		if r.URL.Query().Get("modrinth") != "AANobbMI,lithium,no-such-mod-xyz" {
			t.Errorf("query = %s", r.URL.RawQuery)
		}
	}))
	got, err := c.LookupBatch(context.Background(), model.Modrinth, []string{"AANobbMI", "lithium", "no-such-mod-xyz", "a,b", ""})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["AANobbMI"].Identity.ModDexID != 22259 || got["AANobbMI"].Rating == nil || got["lithium"].Identity.Slug != "lithium" {
		t.Fatalf("batch = %+v", got)
	}
}

func TestLookupBatchChunksAndReportsAmbiguity(t *testing.T) {
	var sizes []int
	c := client(t, "", func(w http.ResponseWriter, r *http.Request) {
		sizes = append(sizes, len(strings.Split(r.URL.Query().Get("moddex"), ",")))
		_, _ = w.Write([]byte(`{"data":{"moddex":{"v0":{"ambiguous":true,"candidates":[{"id":1,"slug":"v0","type":"mod"}]}}}}`))
	})
	values := make([]string, 150)
	for i := range values {
		values[i] = "v" + strconv.Itoa(i)
	}
	got, err := c.LookupBatch(context.Background(), "", values)
	if err != nil || !slices.Equal(sizes, []int{100, 50}) || len(got["v0"].Candidates) != 1 {
		t.Fatalf("sizes %v, got %+v, err %v", sizes, got, err)
	}
	if _, err := c.LookupBatch(context.Background(), model.GitHub, values); model.CodeOf(err) != model.CodeNotFound {
		t.Fatalf("err = %v", err)
	}
}

func TestSearch(t *testing.T) {
	c := client(t, "", serve(t, "/api/v2/projects", fixture(t, "search.json"), func(r *http.Request) {
		q := r.URL.Query()
		if q.Get("q") != "sodium" || q.Get("type") != "mod" || q.Get("loaders") != "neoforge,forge" ||
			q.Get("minecraft_versions") != "1.20.1" || q.Get("per_page") != "50" {
			t.Errorf("query = %s", r.URL.RawQuery)
		}
	}))
	hits, err := c.Search(context.Background(), platform.Query{Text: " sodium ", Type: model.TypeMod, Minecraft: "1.20.1", Loader: "neoforge", Limit: 500})
	if err != nil || len(hits) != 2 {
		t.Fatalf("hits = %+v, %v", hits, err)
	}
	first := hits[0]
	if first.Identity != sodium() || !slices.Equal(first.From, []string{"moddex"}) || first.PageURL != "https://moddex.gg/mod/sodium" {
		t.Errorf("hit = %+v", first)
	}
	if first.Rating == nil || first.Rating.Score != 4.81 || first.Rating.Count != 16 || first.Rating.URL != "https://moddex.gg/mod/sodium#reviews" {
		t.Errorf("rating = %+v", first.Rating)
	}
}

func TestInfo(t *testing.T) {
	c := client(t, "", serve(t, "/api/v2/projects/22259", fixture(t, "project.json"), nil))
	info, err := c.Info(context.Background(), sodium())
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModDexAvailable || info.License != "Polyform Shield 1.0.0" || info.Archived || info.Delisted ||
		info.PageURLs[model.CurseForge] == "" || info.PageURLs[model.Modrinth] == "" || info.Rating == nil ||
		info.IconURL != "https://media.forgecdn.net/avatars/284/773/637298471098686391.png" {
		t.Fatalf("info = %+v", info)
	}
}

// The disclosures, archived and delisted fields are written from the OpenAPI
// document.
func TestInfoFlags(t *testing.T) {
	body := []byte(`{"data":{"id":5,"name":"Old","slug":"old","type":"mod","available":true,
		"rating":{"average":null,"count":0},
		"curseforge":{"id":9,"slug":"old","url":null,"delisted_at":"2026-01-01T00:00:00Z"},"modrinth":null,
		"about":{"disclosures":[{"kind":"telemetry","label":"Telemetry","note":"sends stats"},{"kind":"ai_features","label":"AI features","note":null}],
		"archived":{"source":"modrinth_status"}}}}`)
	c := client(t, "", serve(t, "/api/v2/projects/5", body, nil))
	info, err := c.Project(context.Background(), 5)
	if err != nil {
		t.Fatal(err)
	}
	want := []catalog.Disclosure{{Kind: "telemetry", Text: "Telemetry: sends stats"}, {Kind: "ai_features", Text: "AI features"}}
	if !info.Archived || !info.Delisted || info.Rating != nil || !slices.Equal(info.Disclosures, want) || len(info.PageURLs) != 0 {
		t.Fatalf("info = %+v", info)
	}
}

func row(platformName, fileID, minecraft, loader string) string {
	return `{"platform":"` + platformName + `","curseforge_file_id":"` + fileID + `","minecraft_versions":["` + minecraft +
		`"],"loaders":["` + loader + `"],"file_name":"` + fileID + `.jar","file_size":10,"display_name":"d` + fileID + `"}`
}

func page(last int, rows ...string) []byte {
	return []byte(`{"data":[` + strings.Join(rows, ",") + `],"meta":{"last_page":` + strconv.Itoa(last) + `,"platform":"curseforge"}}`)
}

func filter() platform.Filter {
	return platform.Filter{Minecraft: "1.21.1", Loaders: []string{"neoforge"}}
}

func TestCounterpartsRecorded(t *testing.T) {
	body := []byte(strings.Replace(string(fixture(t, "files.json")), `"last_page":13`, `"last_page":1`, 1))
	c := client(t, "", serve(t, "/api/v2/projects/22259/files", body, func(r *http.Request) {
		q := r.URL.Query()
		if q.Get("platform") != "curseforge" || q.Get("minecraft_version") != "1.21.1" || q.Get("loader") != "neoforge" {
			t.Errorf("query = %s", r.URL.RawQuery)
		}
	}))
	got, err := c.Counterparts(context.Background(), sodium(), model.CurseForge, filter())
	if err != nil || !got.Complete || len(got.Items) != 2 {
		t.Fatalf("candidates = %+v, %v", got, err)
	}
	file := got.Items[0].File
	if file.Source != model.CurseForge || file.ProjectID != "394468" || file.FileID != "10139633" || file.Size != 1298426 ||
		got.Items[0].Version != "0.8.15" || got.Items[0].Published.IsZero() || file.URL != "" {
		t.Fatalf("candidate = %+v", got.Items[0])
	}
}

func TestCounterpartsPagesAndFilters(t *testing.T) {
	c := client(t, "", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "1" {
			_, _ = w.Write(page(2,
				row("curseforge", "1", "1.21.1", "neoforge"),
				row("curseforge", "2", "1.21", "neoforge"),
				row("curseforge", "3", "1.21.1", "fabric"),
				row("modrinth", "4", "1.21.1", "neoforge")))
			return
		}
		_, _ = w.Write(page(2, row("curseforge", "5", "1.21.1", "NeoForge"), row("curseforge", "1", "1.21.1", "neoforge")))
	})
	got, err := c.Counterparts(context.Background(), sodium(), model.CurseForge, filter())
	if err != nil || !got.Complete {
		t.Fatalf("candidates = %+v, %v", got, err)
	}
	var ids []string
	for _, item := range got.Items {
		ids = append(ids, item.File.FileID)
	}
	if !slices.Equal(ids, []string{"1", "5"}) || got.Items[0].Version != "d1" {
		t.Fatalf("ids = %v", ids)
	}
}

func TestCounterpartsIncomplete(t *testing.T) {
	handlers := map[string]http.HandlerFunc{
		"second page fails": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("page") == "1" {
				_, _ = w.Write(page(3, row("curseforge", "1", "1.21.1", "neoforge")))
				return
			}
			w.WriteHeader(http.StatusInternalServerError)
		},
		"file without an ID": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write(page(1, row("curseforge", "1", "1.21.1", "neoforge"), row("curseforge", "", "1.21.1", "neoforge")))
		},
		"second loader fails": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("loader") == "neoforge" {
				_, _ = w.Write(page(1, row("curseforge", "1", "1.21.1", "neoforge")))
				return
			}
			w.WriteHeader(http.StatusInternalServerError)
		},
	}
	for name, handler := range handlers {
		f := platform.Filter{Minecraft: "1.21.1", Loaders: []string{"neoforge", "forge"}}
		got, err := client(t, "", handler).Counterparts(context.Background(), sodium(), model.CurseForge, f)
		if err != nil || got.Complete || len(got.Items) != 1 {
			t.Errorf("%s: candidates = %+v, %v", name, got, err)
		}
	}
}

func TestCounterpartsFailures(t *testing.T) {
	c := client(t, "", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
	if _, err := c.Counterparts(context.Background(), sodium(), model.CurseForge, filter()); err == nil {
		t.Error("first page failure: no error")
	}
	c = client(t, "", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{}`)) })
	if _, err := c.Counterparts(context.Background(), sodium(), model.CurseForge, filter()); model.CodeOf(err) != model.CodePlatform {
		t.Errorf("no paging data: err = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	c = client(t, "", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "1" {
			_, _ = w.Write(page(2, row("curseforge", "1", "1.21.1", "neoforge")))
			return
		}
		cancel()
		<-r.Context().Done()
	})
	if _, err := c.Counterparts(ctx, sodium(), model.CurseForge, filter()); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: err = %v", err)
	}
}

// A project found by one platform's ID is looked up first; one without a listing
// on the other platform has a complete, empty list.
func TestCounterpartsResolvesIdentity(t *testing.T) {
	c := client(t, "", serve(t, "/api/v2/lookup/modrinth/AAAA", []byte(`{"data":{"id":7,"type":"mod","modrinth":{"id":"AAAA"},"curseforge":null}}`), nil))
	id := catalog.Identity{ModDexID: 0, ModrinthID: "AAAA", CurseForgeID: "", Slug: "a", Name: "A", Type: model.TypeMod}
	got, err := c.Counterparts(context.Background(), id, model.CurseForge, filter())
	if err != nil || !got.Complete || len(got.Items) != 0 {
		t.Fatalf("candidates = %+v, %v", got, err)
	}
}

func TestCounterpartsMergedListings(t *testing.T) {
	sources := func(extra string) []byte {
		return []byte(`{"data":{"id":7,"type":"mod","modrinth":{"id":"AAAA"},"curseforge":{"id":1},"sources":[
			{"platform":"curseforge","platform_id":"1","loaders":[{"slug":"fabric"}]},
			{"platform":"curseforge","platform_id":"2","loaders":[{"slug":"neoforge"}]}` + extra + `]}}`)
	}
	for _, tc := range []struct {
		extra    string
		project  string
		complete bool
	}{
		{"", "2", true},
		{`,{"platform":"curseforge","platform_id":"3","loaders":[{"slug":"neoforge"}]}`, "1", false},
	} {
		c := client(t, "", func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/files") {
				_, _ = w.Write(page(1, row("curseforge", "10", "1.21.1", "neoforge")))
				return
			}
			_, _ = w.Write(sources(tc.extra))
		})
		id, err := c.Lookup(context.Background(), catalog.Ref{Source: model.Modrinth, Value: "AAAA", Type: ""})
		if err != nil {
			t.Fatal(err)
		}
		got, err := c.Counterparts(context.Background(), id, model.CurseForge, filter())
		if err != nil || got.Complete != tc.complete || len(got.Items) != 1 || got.Items[0].File.ProjectID != tc.project {
			t.Errorf("candidates = %+v, %v", got, err)
		}
	}
}

func TestDependencies(t *testing.T) {
	c := client(t, "", serve(t, "/api/v2/projects/1056896/dependencies", fixture(t, "dependencies.json"), nil))
	got, err := c.Dependencies(context.Background(), 1056896, "")
	if err != nil || len(got) != 1 || got[0].Relation != "required" || got[0].Identity != sodium() {
		t.Fatalf("dependencies = %+v, %v", got, err)
	}
}

func TestDependenciesUnknownAndIncompatible(t *testing.T) {
	body := []byte(`{"data":[{"relation_type":"optional","name":"Lib","curseforge_id":4,"modrinth_id":null,"project":null}],
		"incompatible":[{"relation_type":"incompatible","name":"Bad","curseforge_id":null,"modrinth_id":"BBBB","project":null}],
		"meta":{"last_page":1}}`)
	c := client(t, "", serve(t, "/api/v2/projects/1/dependencies", body, func(r *http.Request) {
		if r.URL.Query().Get("platform") != "modrinth" {
			t.Errorf("query = %s", r.URL.RawQuery)
		}
	}))
	got, err := c.Dependencies(context.Background(), 1, model.Modrinth)
	if err != nil || len(got) != 2 || got[0].Identity.CurseForgeID != "4" || got[1].Identity.ModrinthID != "BBBB" {
		t.Fatalf("dependencies = %+v, %v", got, err)
	}
}

// Pairing asks by ID for what add looked up by name.
func TestLookupIsRemembered(t *testing.T) {
	var calls atomic.Int32
	c := client(t, "", func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_, _ = w.Write(fixture(t, "lookup.json"))
	})
	for _, ref := range []catalog.Ref{
		{Source: "", Value: "sodium", Type: ""},
		{Source: model.Modrinth, Value: "AANobbMI", Type: model.TypeMod},
		{Source: model.CurseForge, Value: "394468", Type: ""},
	} {
		id, err := c.Lookup(t.Context(), ref)
		if err != nil || id != sodium() {
			t.Fatalf("%+v = %+v, %v", ref, id, err)
		}
	}
	if calls.Load() != 1 {
		t.Errorf("%d requests, want 1", calls.Load())
	}
	// A number is one platform's ID, not the other's.
	if _, err := c.Lookup(t.Context(), catalog.Ref{Source: model.Modrinth, Value: "394468", Type: ""}); err != nil || calls.Load() != 2 {
		t.Errorf("%v after %d requests", err, calls.Load())
	}
}
