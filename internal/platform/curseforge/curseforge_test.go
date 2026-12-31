package curseforge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/rigerc/packdex/internal/httpx"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

// The responses are written from the schemas at docs.curseforge.com/rest-api;
// none are recorded, since that needs an API key.

// Fixtures are JSON literals with the documented field names, decoded so that
// tests can adjust single fields.
func fixture[T any](t *testing.T, text string) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func modOf(t *testing.T, id, class int, slug string) mod {
	t.Helper()
	return fixture[mod](t, fmt.Sprintf(`{"id":%d,"gameId":432,"classId":%d,"slug":%q,"name":"N","summary":"s",
		"status":4,"downloadCount":12,"allowModDistribution":true,
		"links":{"websiteUrl":"https://www.curseforge.com/minecraft/mc-mods/%s"}}`, id, class, slug, slug))
}

func fileOf(t *testing.T, id, modID, day int, tags ...string) file {
	t.Helper()
	f := fixture[file](t, fmt.Sprintf(`{"id":%d,"gameId":432,"modId":%d,"isAvailable":true,
		"displayName":"mod-%d.jar","fileName":"mod-%d.jar","releaseType":1,"fileDate":"2025-01-%02dT00:00:00Z",
		"fileLength":100,"fileFingerprint":4000000000,
		"hashes":[{"value":"bb","algo":2},{"value":"AA","algo":1}]}`, id, modID, id, id, day))
	f.GameVersions = tags
	return f
}

func data[T any](v T) string { return encode(envelope[T]{Data: v, Pagination: nil}) }

func paged(v []file, total int) string {
	return encode(envelope[[]file]{Data: v, Pagination: &pagination{TotalCount: total}})
}

func encode[T any](v T) string {
	out, err := json.Marshal(v)
	if err != nil {
		return err.Error()
	}
	return string(out)
}

type api struct {
	mu       sync.Mutex
	requests []string
	handle   func(r *http.Request, body string) (int, string)
}

func newClient(t *testing.T, handle func(r *http.Request, body string) (int, string)) (*Client, *api) {
	t.Helper()
	a := &api{mu: sync.Mutex{}, requests: nil, handle: handle}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "secret" {
			t.Errorf("request without key: %s", r.URL)
		}
		body, _ := io.ReadAll(r.Body)
		a.mu.Lock()
		a.requests = append(a.requests, r.Method+" "+r.URL.String())
		status, reply := a.handle(r, string(body))
		a.mu.Unlock()
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(server.Close)
	hc := httpx.New(httpx.Options{
		UserAgent: "packdex/test", Timeout: 0, Retries: -1, MaxRetryAfter: 0, PerMinute: 0,
		CacheDir: "", Transport: nil, Sleep: nil, Now: nil,
	})
	return New(hc, server.URL+"/", "secret"), a
}

func TestKeyMissing(t *testing.T) {
	c := New(nil, "", "") // a request would panic on the nil client
	ctx := context.Background()
	_, e1 := c.Project(ctx, "1")
	_, e2 := c.Projects(ctx, []string{"1"})
	_, e3 := c.Search(ctx, platform.Query{Text: "a", Type: "", Minecraft: "", Loader: "", Limit: 0})
	_, e4 := c.Releases(ctx, "1", platform.Filter{Minecraft: "", Loaders: nil})
	_, e5 := c.Release(ctx, "1", "2")
	_, e6 := c.ByHash(ctx, []model.Hashes{{SHA1: "", SHA512: "", Fingerprint: 1}})
	_, e7 := c.Open(ctx, model.FileRef{})
	_, e8 := c.Files(ctx, []string{"1"})
	for i, err := range []error{e1, e2, e3, e4, e5, e6, e7, e8} {
		var me *model.Error
		if !errors.As(err, &me) || me.Code != model.CodeKeyMissing {
			t.Fatalf("call %d: %v", i, err)
		}
		if !strings.Contains(me.Hint, "CURSEFORGE_API_KEY") || !strings.Contains(me.Hint, "packdex config set") {
			t.Fatalf("hint = %q", me.Hint)
		}
	}
	if c.base != DefaultBaseURL || c.Name() != model.CurseForge {
		t.Fatalf("base = %s", c.base)
	}
}

func TestProject(t *testing.T) {
	c, _ := newClient(t, func(r *http.Request, _ string) (int, string) {
		q := r.URL.Query()
		switch {
		case r.URL.Path == "/v1/mods/5":
			m := modOf(t, 5, 6552, "shade")
			m.Status, m.AllowModDistribution = 8, nil
			m.Logo.ThumbnailURL = "https://media.forgecdn.net/shade.png"
			m.LatestFiles = []file{fileOf(t, 1, 5, 1, "Client")}
			return 200, data(m)
		case r.URL.Path == "/v1/mods/6":
			return 200, data(modOf(t, 6, 4471, "a-modpack"))
		case r.URL.Path == "/v1/mods/search" && q.Get("slug") == "jei" && q.Get("classId") == "6":
			return 200, data([]mod{modOf(t, 1, 6, "jei-extra"), modOf(t, 2, 6, "jei")})
		case r.URL.Path == "/v1/mods/search" && q.Get("slug") == "both" && q.Get("classId") != "6552":
			class, _ := strconv.Atoi(q.Get("classId"))
			return 200, data([]mod{modOf(t, class, class, "both")})
		case r.URL.Path == "/v1/mods/search":
			return 200, data([]mod{})
		}
		return 404, "{}"
	})
	ctx := context.Background()

	byID, err := c.Project(ctx, "5")
	if err != nil {
		t.Fatal(err)
	}
	if byID.Type != model.TypeShader || byID.Side != model.SideClient || !byID.Archived || byID.Distribution != nil || byID.License != "" ||
		byID.IconURL != "https://media.forgecdn.net/shade.png" {
		t.Fatalf("project = %+v", byID)
	}
	bySlug, err := c.Project(ctx, "jei")
	if err != nil || bySlug.ID != "2" || bySlug.Side != "" || bySlug.PageURL == "" {
		t.Fatalf("project = %+v, %v", bySlug, err)
	}
	for ref, code := range map[string]model.Code{
		"both": model.CodeAmbiguous, "nope": model.CodeNotFound, "6": model.CodeNotFound, "7": model.CodeNotFound,
	} {
		if _, err := c.Project(ctx, ref); model.CodeOf(err) != code {
			t.Errorf("%s: %v", ref, err)
		}
	}
}

func TestProjectsAndSearch(t *testing.T) {
	c, a := newClient(t, func(r *http.Request, body string) (int, string) {
		if r.URL.Path == "/v1/mods" && r.Method == http.MethodPost && body == `{"modIds":[2,3]}` {
			return 200, data([]mod{modOf(t, 2, 12, "pack")})
		}
		if r.URL.Path == "/v1/mods/search" {
			return 200, data([]mod{modOf(t, 1, 6, "one"), modOf(t, 9, 4471, "modpack")})
		}
		return 400, "{}"
	})
	ctx := context.Background()

	got, err := c.Projects(ctx, []string{"3", "2", "slug", "2"})
	if err != nil || len(got) != 1 || got["2"].Type != model.TypeResourcePack {
		t.Fatalf("projects = %v, %v", got, err)
	}
	found, err := c.Search(ctx, platform.Query{Text: "on e", Type: model.TypeMod, Minecraft: "1.21.1", Loader: "NeoForge", Limit: 500})
	if err != nil || len(found) != 1 || found[0].Slug != "one" {
		t.Fatalf("search = %v, %v", found, err)
	}
	last := a.requests[len(a.requests)-1]
	for _, part := range []string{"gameId=432", "classId=6", "searchFilter=on+e", "gameVersion=1.21.1", "modLoaderType=6", "pageSize=50"} {
		if !strings.Contains(last, part) {
			t.Errorf("%s lacks %s", last, part)
		}
	}
	if _, err := c.Search(ctx, platform.Query{Text: "x", Type: model.TypeMod, Minecraft: "1.21.1", Loader: "quilt", Limit: 1}); err != nil {
		t.Fatal(err)
	}
	if last := a.requests[len(a.requests)-1]; !strings.Contains(last, "modLoaderTypes=%5B5%2C4%5D") {
		t.Errorf("quilt search: %s", last)
	}
}

func TestReleasesPagesFiltersAndSorts(t *testing.T) {
	neo := []string{"1.20.1", "NeoForge", "Client", "Server"}
	var files []file
	for i := 1; i <= 60; i++ {
		files = append(files, fileOf(t, i, 7, 1, neo...))
	}
	files[0] = fileOf(t, 1, 7, 3, "1.20.1") // untagged: trusted to the API filter
	files[0].ReleaseType, files[0].DisplayName = 2, "Mod 2.0"
	files[0].Dependencies = fixture[file](t, `{"dependencies":[{"modId":10,"relationType":3},{"modId":11,"relationType":2},
		{"modId":12,"relationType":5},{"modId":13,"relationType":1}]}`).Dependencies
	files[1] = fileOf(t, 2, 7, 9, "1.21.1", "NeoForge") // wrong Minecraft
	files[2] = fileOf(t, 3, 7, 9, "1.20.1", "Fabric")   // wrong loader
	files[3] = fileOf(t, 4, 7, 9, neo...)
	files[3].IsAvailable = false
	files[4] = fileOf(t, 5, 7, 2, "1.20.1", "Forge")
	files[4].ReleaseType = 3

	c, _ := newClient(t, func(r *http.Request, _ string) (int, string) {
		if r.URL.Path == "/v1/mods/7" {
			m := modOf(t, 7, 6, "m")
			*m.AllowModDistribution = false
			return 200, data(m)
		}
		q := r.URL.Query()
		if q.Get("gameVersion") != "1.20.1" || q.Get("pageSize") != "50" {
			return 400, "{}"
		}
		index, _ := strconv.Atoi(q.Get("index"))
		if q.Get("modLoaderType") == "1" {
			return 200, paged([]file{files[4]}, 1)
		}
		return 200, paged(files[index:min(index+50, len(files))], len(files))
	})

	got, err := c.Releases(context.Background(), "7", platform.Filter{Minecraft: "1.20.1", Loaders: []string{"neoforge", "forge"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 57 {
		t.Fatalf("got %d releases", len(got))
	}
	first, second := got[0], got[1]
	if first.File.FileID != "1" || first.Version != "Mod 2.0" || first.Channel != model.ChannelBeta || !slices.Equal(first.Loaders, []string{"neoforge"}) {
		t.Fatalf("first = %+v", first)
	}
	kinds := []platform.DependencyKind{platform.DependencyRequired, platform.DependencyOptional, platform.DependencyIncompatible}
	if len(first.Dependencies) != 3 {
		t.Fatalf("dependencies = %+v", first.Dependencies)
	}
	for i, d := range first.Dependencies {
		if d.Kind != kinds[i] || d.ProjectID != strconv.Itoa(10+i) {
			t.Fatalf("dependency = %+v", d)
		}
	}
	if second.File.FileID != "5" || second.Channel != model.ChannelAlpha || second.Version != "mod-5" {
		t.Fatalf("second = %+v", second)
	}
	if got[2].File.FileID != "60" { // same date: higher ID first
		t.Fatalf("third = %+v", got[2].File)
	}
	ref := got[2].File
	if ref.URL != "" || ref.Hashes.SHA1 != "aa" || ref.Hashes.Fingerprint != 4000000000 || ref.Size != 100 ||
		ref.Distribution == nil || *ref.Distribution || !slices.Equal(got[2].Minecraft, []string{"1.20.1"}) {
		t.Fatalf("file = %+v", ref)
	}
}

func TestReleasesFailures(t *testing.T) {
	page := func(n int) []file {
		var out []file
		for i := range n {
			out = append(out, fileOf(t, i+1, 7, 1))
		}
		return out
	}
	tests := []struct {
		name   string
		second func() (int, string)
		code   model.Code
	}{
		{name: "error on page two", second: func() (int, string) { return 500, "{}" }, code: model.CodePlatform},
		{name: "rate limit on page two", second: func() (int, string) { return 429, "{}" }, code: model.CodeRateLimited},
		{name: "empty page two", second: func() (int, string) { return 200, paged(nil, 80) }, code: model.CodePlatform},
		{name: "no pagination", second: func() (int, string) { return 200, data(page(1)) }, code: model.CodePlatform},
		{name: "not JSON shape", second: func() (int, string) { return 200, `"text"` }, code: model.CodePlatform},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := newClient(t, func(r *http.Request, _ string) (int, string) {
				switch {
				case r.URL.Path == "/v1/mods/7":
					return 200, data(modOf(t, 7, 6, "m"))
				case r.URL.Query().Get("index") == "0":
					return 200, paged(page(50), 80)
				}
				return tt.second()
			})
			got, err := c.Releases(context.Background(), "7", platform.Filter{Minecraft: "", Loaders: nil})
			if got != nil || model.CodeOf(err) != tt.code {
				t.Fatalf("got %d releases, err %v", len(got), err)
			}
		})
	}
}

func TestBadArguments(t *testing.T) {
	c, _ := newClient(t, func(*http.Request, string) (int, string) { return 401, "{}" })
	ctx := context.Background()
	none := platform.Filter{Minecraft: "", Loaders: nil}
	if _, err := c.Releases(ctx, "slug", none); model.CodeOf(err) != model.CodeNotFound {
		t.Error(err)
	}
	if _, err := c.Release(ctx, "1", "x"); model.CodeOf(err) != model.CodeNotFound {
		t.Error(err)
	}
	_, err := c.Releases(ctx, "1", none)
	if model.CodeOf(err) != model.CodeUnauthorized || strings.Contains(err.Error(), "secret") {
		t.Error(err)
	}
}

func TestByHashAndFiles(t *testing.T) {
	original := fileOf(t, 1, 7, 1)
	reupload := fileOf(t, 2, 8, 2)
	c, a := newClient(t, func(r *http.Request, body string) (int, string) {
		switch r.URL.Path {
		case "/v1/fingerprints/432":
			if body != `{"fingerprints":[5,4000000000]}` {
				return 400, "{}"
			}
			return 200, `{"data":{"exactMatches":[{"id":8,"file":` + encode(reupload) + `},{"id":7,"file":` + encode(original) + `}]}}`
		case "/v1/mods/files":
			return 200, data([]file{reupload})
		case "/v1/mods":
			closed := modOf(t, 8, 6, "b")
			*closed.AllowModDistribution = false
			return 200, data([]mod{modOf(t, 7, 6, "a"), closed})
		}
		return 404, "{}"
	})
	ctx := context.Background()

	plain := model.Hashes{SHA1: "", SHA512: "s", Fingerprint: 4000000000}
	exact := model.Hashes{SHA1: "AA", SHA512: "", Fingerprint: 4000000000}
	other := model.Hashes{SHA1: "cc", SHA512: "", Fingerprint: 4000000000}
	miss := model.Hashes{SHA1: "", SHA512: "", Fingerprint: 5}
	unknown := model.Hashes{SHA1: "aa", SHA512: "", Fingerprint: 0}
	got, err := c.ByHash(ctx, []model.Hashes{plain, exact, other, miss, unknown})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[plain].File.FileID != "1" || got[exact].File.ProjectID != "7" || !*got[plain].File.Distribution {
		t.Fatalf("got %+v", got)
	}

	files, err := c.Files(ctx, []string{"2", "99", "x"})
	if err != nil || len(files) != 1 || *files["2"].File.Distribution {
		t.Fatalf("files = %+v, %v", files, err)
	}

	before := len(a.requests)
	if empty, err := c.ByHash(ctx, []model.Hashes{unknown}); err != nil || len(empty) != 0 || len(a.requests) != before {
		t.Fatalf("no fingerprint must send nothing: %v %v", empty, err)
	}
}

func TestOpen(t *testing.T) {
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "" {
			t.Error("the key reached the download host")
		}
		if r.URL.Path == "/gone" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = io.WriteString(w, "jar bytes")
	}))
	defer cdn.Close()

	urls := map[string]string{"1": cdn.URL + "/ok", "3": cdn.URL + "/ok", "4": cdn.URL + "/gone"}
	c, _ := newClient(t, func(r *http.Request, _ string) (int, string) {
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v1/mods/"), "/")
		if len(parts) == 1 {
			id, _ := strconv.Atoi(parts[0])
			m := modOf(t, id, 6, "m")
			*m.AllowModDistribution = id != 8
			return 200, data(m)
		}
		modID, _ := strconv.Atoi(parts[0])
		id, _ := strconv.Atoi(parts[2])
		f := fileOf(t, id, modID, 1)
		f.DownloadURL = urls[parts[2]]
		return 200, data(f)
	})
	ref := func(project, file string) model.FileRef {
		var f model.FileRef
		f.Source, f.ProjectID, f.FileID = model.CurseForge, project, file
		return f
	}
	ctx := context.Background()

	body, err := c.Open(ctx, ref("7", "1"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(body)
	if cerr := body.Close(); err != nil || cerr != nil || string(got) != "jar bytes" {
		t.Fatalf("%q %v %v", got, err, cerr)
	}

	for _, manual := range []model.FileRef{ref("7", "2"), ref("8", "3")} {
		_, err := c.Open(ctx, manual)
		var me *model.Error
		link := "https://www.curseforge.com/minecraft/mc-mods/m/files/" + manual.FileID
		if !errors.As(err, &me) || me.Code != model.CodeManualDownload || !strings.Contains(me.Hint, link) {
			t.Fatalf("err = %v", err)
		}
	}
	if _, err := c.Open(ctx, ref("7", "4")); model.CodeOf(err) != model.CodePlatform {
		t.Fatalf("err = %v", err)
	}
}
