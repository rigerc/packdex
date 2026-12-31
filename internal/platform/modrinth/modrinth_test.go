package modrinth

import (
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/httpx"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

func serve(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	return serveWithToken(t, "", h)
}

func serveWithToken(t *testing.T, token string, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return New(httpx.New(httpx.Options{
		UserAgent: "test", Timeout: 0, Retries: -1, MaxRetryAfter: 0, PerMinute: 0, CacheDir: "",
		Transport: nil, Sleep: nil, Now: nil,
	}), srv.URL, token)
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := fs.ReadFile(os.DirFS("testdata"), name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func reply(t *testing.T, w http.ResponseWriter, body []byte) {
	t.Helper()
	if _, err := w.Write(body); err != nil {
		t.Error(err)
	}
}

func TestNewDefaults(t *testing.T) {
	c := New(nil, "", "")
	if c.base != defaultBaseURL || c.Name() != model.Modrinth {
		t.Fatalf("base %q, name %q", c.base, c.Name())
	}
}

const sodiumIcon = "https://cdn.modrinth.com/data/AANobbMI/295862f4724dc3f78df3447ad6072b2dcd3ef0c9_96.webp"

func TestProject(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/project/sodium" {
			http.NotFound(w, r)
			return
		}
		reply(t, w, fixture(t, "project.json"))
	})
	p, err := c.Project(context.Background(), "sodium")
	if err != nil {
		t.Fatal(err)
	}
	if p.ID != "AANobbMI" || p.Type != model.TypeMod || p.Side != model.SideClient ||
		p.License != "LicenseRef-Polyform-Shield-1.0.0" || p.PageURL != "https://modrinth.com/mod/sodium" ||
		p.IconURL != sodiumIcon || !slices.Equal(p.Categories, []string{"optimization"}) {
		t.Fatalf("project: %+v", p)
	}
	for _, ref := range []string{"missing", "", ".."} {
		if _, err := c.Project(context.Background(), ref); model.CodeOf(err) != model.CodeNotFound {
			t.Errorf("Project(%q) = %v", ref, err)
		}
	}
}

func TestEntryType(t *testing.T) {
	tests := []struct {
		kind    string
		loaders []string
		want    model.Type
		ok      bool
	}{
		{"mod", []string{"datapack", "neoforge"}, model.TypeMod, true},
		{"mod", nil, model.TypeMod, true},
		{"mod", []string{"datapack"}, model.TypeMod, false},
		{"mod", []string{"paper", "spigot"}, model.TypeMod, false},
		{"resourcepack", []string{"minecraft"}, model.TypeResourcePack, true},
		{"shader", []string{"iris"}, model.TypeShader, true},
		{"modpack", []string{"neoforge"}, "", false},
		{"plugin", nil, "", false},
	}
	for _, tt := range tests {
		got, ok := entryType(tt.kind, tt.loaders)
		if ok != tt.ok || (ok && got != tt.want) {
			t.Errorf("entryType(%q, %v) = %q, %v", tt.kind, tt.loaders, got, ok)
		}
	}
}

func TestProjectUnsupportedType(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		reply(t, w, []byte(`{"id":"P","slug":"pack","project_type":"modpack"}`))
	})
	_, err := c.Project(context.Background(), "pack")
	if model.CodeOf(err) != model.CodeNoVersion || !strings.Contains(err.Error(), `"pack"`) {
		t.Fatalf("err = %v", err)
	}
}

func TestDetectSide(t *testing.T) {
	tests := []struct {
		client, server string
		want           model.Side
	}{
		{"required", "required", model.SideBoth},
		{"required", "optional", model.SideBoth},
		{"optional", "required", model.SideBoth},
		{"required", "unsupported", model.SideClient},
		{"unsupported", "optional", model.SideServer},
		{"unsupported", "unsupported", ""},
		{"unknown", "unknown", ""},
		{"required", "unknown", ""},
	}
	for _, tt := range tests {
		if got := detectSide(tt.client, tt.server); got != tt.want {
			t.Errorf("detectSide(%q, %q) = %q, want %q", tt.client, tt.server, got, tt.want)
		}
	}
}

func TestProjectsChunks(t *testing.T) {
	var requests int
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		var ids []string
		if err := json.Unmarshal([]byte(r.URL.Query().Get("ids")), &ids); err != nil {
			t.Error(err)
		}
		if len(ids) > idChunk {
			t.Errorf("chunk of %d", len(ids))
		}
		if requests == 1 {
			reply(t, w, []byte(`[{"id":"a","project_type":"shader"},{"id":"b","project_type":"modpack"}]`))
			return
		}
		reply(t, w, []byte(`[]`))
	})
	ids := make([]string, idChunk+1)
	for i := range ids {
		ids[i] = "a"
	}
	got, err := c.Projects(context.Background(), ids)
	if err != nil {
		t.Fatal(err)
	}
	if requests != 2 || len(got) != 1 || got["a"].Side != model.SideClient {
		t.Fatalf("requests %d, got %+v", requests, got)
	}
}

func TestSearch(t *testing.T) {
	var facets, limit string
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		facets, limit = r.URL.Query().Get("facets"), r.URL.Query().Get("limit")
		reply(t, w, fixture(t, "search.json"))
	})
	got, err := c.Search(context.Background(), platform.Query{
		Text: "sodium", Type: model.TypeMod, Minecraft: "1.21.1", Loader: "neoforge", Limit: 500,
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `[["project_type:mod"],["versions:1.21.1"],["categories:neoforge"]]`
	if facets != want || limit != "100" {
		t.Fatalf("facets %s, limit %s", facets, limit)
	}
	if len(got) != 2 || got[0].ID != "AANobbMI" || got[0].License == "" || got[0].Side != model.SideClient ||
		got[0].IconURL != sodiumIcon || got[0].Categories != nil {
		t.Fatalf("got %+v", got)
	}
	if _, err := c.Search(context.Background(), platform.Query{Text: "", Type: model.TypeMod, Minecraft: "", Loader: "quilt", Limit: 0}); err != nil {
		t.Fatal(err)
	}
	if want := `[["project_type:mod"],["categories:quilt","categories:fabric"]]`; facets != want {
		t.Fatalf("facets %s", facets)
	}
	if _, err := c.Search(context.Background(), platform.Query{
		Text: "", Type: "", Minecraft: "", Loader: "neoforge", Limit: 0,
	}); err != nil {
		t.Fatal(err)
	}
	if facets != `[["project_type:mod","project_type:resourcepack","project_type:shader"]]` || limit != "" {
		t.Fatalf("facets %s, limit %s", facets, limit)
	}
}

func TestReleases(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/project/AANobbMI/version" || q.Get("game_versions") != `["1.21.1"]` ||
			q.Get("loaders") != `["neoforge"]` {
			t.Errorf("request %s", r.URL)
		}
		reply(t, w, fixture(t, "versions.json"))
	})
	got, err := c.Releases(context.Background(), "AANobbMI",
		platform.Filter{Minecraft: "1.21.1", Loaders: []string{"neoforge"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Published.Before(got[1].Published) {
		t.Fatalf("got %+v", got)
	}
	f := got[0].File
	if f.FileID != "npJ9iftz" || f.ProjectID != "AANobbMI" || f.Size != 1298426 ||
		len(f.Hashes.SHA512) != 128 || len(f.Hashes.SHA1) != 40 {
		t.Fatalf("file %+v", f)
	}
}

func TestDependenciesAndPrimaryFile(t *testing.T) {
	const version = `{"id":"v1","project_id":"p","version_type":"beta","loaders":["NeoForge"],
	 "files":[{"filename":"other.jar"},{"filename":"main.jar","primary":true}],
	 "dependencies":[
	  {"version_id":"dv","dependency_type":"required"},
	  {"version_id":"gone","dependency_type":"optional"},
	  {"project_id":"x","dependency_type":"incompatible"},
	  {"project_id":"e","dependency_type":"embedded"},
	  {"file_name":"ext.jar","dependency_type":"required"}]}`
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/versions" {
			if got := r.URL.Query().Get("ids"); got != `["dv","gone"]` {
				t.Errorf("ids %s", got)
			}
			reply(t, w, []byte(`[{"id":"dv","project_id":"dp"}]`))
			return
		}
		reply(t, w, []byte(version))
	})
	got, err := c.Release(context.Background(), "p", "v1")
	if err != nil {
		t.Fatal(err)
	}
	want := []platform.Dependency{
		{Kind: platform.DependencyRequired, ProjectID: "dp", VersionID: "dv"},
		{Kind: platform.DependencyOptional, ProjectID: "", VersionID: "gone"},
		{Kind: platform.DependencyIncompatible, ProjectID: "x", VersionID: ""},
	}
	if !slices.Equal(got.Dependencies, want) {
		t.Fatalf("dependencies %+v", got.Dependencies)
	}
	if got.File.Filename != "main.jar" || got.Channel != model.ChannelBeta || got.Loaders[0] != "neoforge" {
		t.Fatalf("release %+v", got)
	}
}

func TestReleaseErrors(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/version/nofile":
			reply(t, w, []byte(`{"id":"nofile"}`))
		case "/project/p/version/1.0":
			reply(t, w, []byte(`{"id":"abc"}`))
		default:
			http.NotFound(w, r)
		}
	})
	tests := []struct {
		project, file string
		want          model.Code
	}{
		{"", "nofile", model.CodeNoVersion},
		{"p", "1.0", model.CodeNotFound},
		{"p", "missing", model.CodeNotFound},
		{"..", "v", model.CodeNotFound},
		{"p", "", model.CodeNotFound},
	}
	for _, tt := range tests {
		if _, err := c.Release(context.Background(), tt.project, tt.file); model.CodeOf(err) != tt.want {
			t.Errorf("Release(%q, %q) = %v", tt.project, tt.file, err)
		}
	}
}

func TestByHash(t *testing.T) {
	var algorithms []string
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Hashes    []string `json:"hashes"`
			Algorithm string   `json:"algorithm"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.Method != http.MethodPost {
			t.Error(r.Method, err)
		}
		algorithms = append(algorithms, body.Algorithm+":"+strings.Join(body.Hashes, ","))
		if body.Algorithm == "sha512" {
			reply(t, w, []byte(`{"long":{"id":"v1","files":[
			 {"filename":"main.jar","primary":true,"hashes":{"sha512":"main"}},
			 {"filename":"extra.jar","hashes":{"sha512":"long"}}]}}`))
			return
		}
		reply(t, w, []byte(`{"short":{"id":"v2","files":[{"filename":"b.jar","hashes":{"sha1":"short"}}]}}`))
	})
	first := model.Hashes{SHA1: "unused", SHA512: "long", Fingerprint: 0}
	second := model.Hashes{SHA1: "short", SHA512: "unknown", Fingerprint: 0}
	third := model.Hashes{SHA1: "", SHA512: "", Fingerprint: 7}
	got, err := c.ByHash(context.Background(), []model.Hashes{first, second, third})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(algorithms, []string{"sha512:long,unknown", "sha1:short"}) {
		t.Fatalf("requests %v", algorithms)
	}
	if len(got) != 2 || got[first].File.Filename != "extra.jar" || got[second].File.FileID != "v2" {
		t.Fatalf("got %+v", got)
	}
}

func TestStatusMapping(t *testing.T) {
	tests := []struct {
		status int
		want   model.Code
	}{
		{http.StatusNotFound, model.CodeNotFound},
		{http.StatusUnauthorized, model.CodeUnauthorized},
		{http.StatusTooManyRequests, model.CodeRateLimited},
		{http.StatusInternalServerError, model.CodePlatform},
		{http.StatusBadRequest, model.CodePlatform},
	}
	for _, tt := range tests {
		c := serve(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(tt.status) })
		ctx := context.Background()
		_, projectErr := c.Project(ctx, "p")
		_, hashErr := c.ByHash(ctx, []model.Hashes{{SHA1: "a", SHA512: "", Fingerprint: 0}})
		_, openErr := c.Open(ctx, model.FileRef{
			Source: model.Modrinth, ProjectID: "", FileID: "", Repo: "", Tag: "", Path: "", Filename: "a.jar",
			Size: 0, Hashes: model.Hashes{SHA1: "", SHA512: "", Fingerprint: 0}, URL: c.base + "/a.jar",
			Distribution: nil,
		})
		for _, err := range []error{projectErr, hashErr, openErr} {
			if model.CodeOf(err) != tt.want {
				t.Errorf("status %d: %v", tt.status, err)
			}
		}
	}
}

func TestToken(t *testing.T) {
	for _, token := range []string{"", "mrp_x"} {
		var api, download []string
		c := serveWithToken(t, token, func(w http.ResponseWriter, r *http.Request) {
			switch sent := r.Header.Get("Authorization"); r.URL.Path {
			case "/a.jar":
				download = append(download, sent)
				reply(t, w, []byte("jar"))
			case "/version_files":
				api = append(api, sent)
				reply(t, w, []byte("{}"))
			default:
				api = append(api, sent)
				reply(t, w, fixture(t, "project.json"))
			}
		})
		ctx := context.Background()
		if _, err := c.Project(ctx, "sodium"); err != nil {
			t.Fatal(err)
		}
		if _, err := c.ByHash(ctx, []model.Hashes{{SHA1: "a", SHA512: "", Fingerprint: 0}}); err != nil {
			t.Fatal(err)
		}
		body, err := c.Open(ctx, model.FileRef{Source: model.Modrinth, Filename: "a.jar", Size: 3, URL: c.base + "/a.jar"})
		if err != nil {
			t.Fatal(err)
		}
		if err := body.Close(); err != nil {
			t.Error(err)
		}
		if !slices.Equal(api, []string{token, token}) || !slices.Equal(download, []string{""}) {
			t.Errorf("token %q: API got %q, download got %q", token, api, download)
		}
	}
}

func TestBadResponse(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) { reply(t, w, []byte(`<html>`)) })
	if _, err := c.Releases(context.Background(), "p",
		platform.Filter{Minecraft: "", Loaders: nil}); model.CodeOf(err) != model.CodePlatform {
		t.Fatalf("err = %v", err)
	}
}

func TestOpen(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) { reply(t, w, []byte("jar")) })
	body, err := c.Open(context.Background(), model.FileRef{
		Source: model.Modrinth, ProjectID: "", FileID: "", Repo: "", Tag: "", Path: "", Filename: "a.jar",
		Size: 3, Hashes: model.Hashes{SHA1: "", SHA512: "", Fingerprint: 0}, URL: c.base + "/a.jar",
		Distribution: nil,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := body.Close(); err != nil {
			t.Error(err)
		}
	}()
	if data, err := io.ReadAll(body); err != nil || string(data) != "jar" {
		t.Fatalf("%q, %v", data, err)
	}
}
