package curseforge

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

// remote is a small CurseForge: project 7 with file 1 and project 8 with file 2.
// File 2 has the fingerprint 4000000000.
func remote(t *testing.T) (*Client, *api) {
	t.Helper()
	files := map[string]file{"1": fileOf(t, 1, 7, 1, "1.21.1", "NeoForge"), "2": fileOf(t, 2, 8, 2, "1.21.1", "NeoForge")}
	one := files["1"]
	one.FileFingerprint = 11
	files["1"] = one
	return newClient(t, func(r *http.Request, _ string) (int, string) {
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v1/"), "/")
		switch {
		case r.URL.Path == "/v1/mods":
			return 200, data([]mod{modOf(t, 7, 6, "seven"), modOf(t, 8, 6, "eight"), modOf(t, 9, 4471, "modpack")})
		case r.URL.Path == "/v1/mods/files":
			return 200, data([]file{files["1"], files["2"]})
		case r.URL.Path == "/v1/fingerprints/432":
			return 200, `{"data":{"exactMatches":[{"file":` + encode(files["2"]) + `}]}}`
		case r.URL.Path == "/v1/mods/search":
			if r.URL.Query().Get("classId") == "6" {
				return 200, data([]mod{modOf(t, 7, 6, "seven")})
			}
			return 200, data([]mod{})
		case len(parts) == 2 && (parts[1] == "7" || parts[1] == "8"):
			id, _ := strconv.Atoi(parts[1])
			return 200, data(modOf(t, id, 6, "m"))
		case len(parts) == 3:
			return 200, paged([]file{files["1"]}, 1)
		case len(parts) == 4 && files[parts[3]].ModID != 0 && strconv.FormatInt(files[parts[3]].ModID, 10) == parts[1]:
			return 200, data(files[parts[3]])
		}
		return 404, "{}"
	})
}

func TestWarm(t *testing.T) {
	c, a := remote(t)
	ctx := context.Background()
	known, unknown := model.Hashes{SHA1: "", SHA512: "", Fingerprint: 4000000000}, model.Hashes{SHA1: "", SHA512: "", Fingerprint: 5}
	needs := platform.Needs{
		Projects: []string{"7", "8", "9", "a-slug", ""}, Releases: []string{"1", "2", "99"}, Hashes: []model.Hashes{known, unknown}, Newest: nil,
	}
	platform.Warm(ctx, c, needs)
	// The files bring their projects; project 9 is all that is left to ask, and
	// one alone is not asked in bulk.
	want := []string{"POST /v1/mods/files", "POST /v1/mods", "POST /v1/fingerprints/432"}
	if !slices.Equal(a.requests, want) {
		t.Fatalf("warming asked %v, want %v", a.requests, want)
	}

	a.requests = nil
	for range 2 {
		if p, err := c.Project(ctx, "7"); err != nil || p.Slug != "seven" {
			t.Errorf("Project = %+v, %v", p, err)
		}
		if r, err := c.Release(ctx, "8", "2"); err != nil || r.File.FileID != "2" || r.File.Distribution == nil {
			t.Errorf("Release = %+v, %v", r, err)
		}
		if found, err := c.ByHash(ctx, []model.Hashes{known, unknown}); err != nil || len(found) != 1 || found[known].File.FileID != "2" {
			t.Errorf("ByHash = %+v, %v", found, err)
		}
		if found, err := c.Projects(ctx, []string{"7", "8"}); err != nil || len(found) != 2 {
			t.Errorf("Projects = %+v, %v", found, err)
		}
	}
	if len(a.requests) != 0 {
		t.Errorf("asked again: %v", a.requests)
	}

	// What the bulk answer leaves out is asked for, to tell why.
	if _, err := c.Release(ctx, "7", "99"); model.CodeOf(err) != model.CodeNotFound {
		t.Errorf("a missing file: %v", err)
	}
	// A file is not accepted for another project than its own.
	if _, err := c.Release(ctx, "7", "2"); model.CodeOf(err) != model.CodeNotFound {
		t.Errorf("a file of another project: %v", err)
	}
	// A project of another kind is refused, also when it is known.
	if _, err := c.Project(ctx, "9"); model.CodeOf(err) != model.CodeNotFound {
		t.Errorf("a modpack: %v", err)
	}
	if _, ok := platform.Newest(c, "7", platform.Filter{Minecraft: "", Loaders: nil}, ""); ok {
		t.Error("the newest file cannot be known")
	}
}

func TestNothingIsAskedTwice(t *testing.T) {
	c, a := remote(t)
	ctx := context.Background()
	for range 2 {
		if p, err := c.Project(ctx, "seven"); err != nil || p.ID != "7" {
			t.Fatalf("Project = %+v, %v", p, err)
		}
		if p, err := c.Project(ctx, "7"); err != nil || p.ID != "7" {
			t.Fatalf("Project = %+v, %v", p, err)
		}
	}
	if len(a.requests) != 3 { // a slug is looked for in each kind
		t.Errorf("a slug took %v", a.requests)
	}
	a.requests = nil
	if _, err := c.Releases(ctx, "7", platform.Filter{Minecraft: "1.21.1", Loaders: []string{"neoforge"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Release(ctx, "7", "1"); err != nil {
		t.Fatal(err)
	}
	if len(a.requests) != 1 {
		t.Errorf("a list and one of its files took %v", a.requests)
	}
}

func TestWarmWithoutKeyOrAnswer(t *testing.T) {
	needs := platform.Needs{
		Projects: []string{"7", "8"}, Releases: []string{"1", "2"},
		Hashes: []model.Hashes{{SHA1: "", SHA512: "", Fingerprint: 1}, {SHA1: "", SHA512: "", Fingerprint: 2}}, Newest: nil,
	}
	New(nil, "", "").Warm(context.Background(), needs) // a request would panic on the nil client

	c, a := newClient(t, func(*http.Request, string) (int, string) { return 500, "{}" })
	c.Warm(context.Background(), needs)
	if len(a.requests) != 1 {
		t.Errorf("%v, want to stop after the first failure", a.requests)
	}
	a.requests = nil
	needs.Releases = nil
	c.Warm(context.Background(), needs)
	if len(a.requests) != 1 {
		t.Errorf("%v, want to stop after the first failure", a.requests)
	}
	if _, err := c.Project(context.Background(), "7"); model.CodeOf(err) != model.CodePlatform {
		t.Errorf("got %v", err)
	}
}

func TestRefusals(t *testing.T) {
	const page = `<HTML><H1>403 ERROR</H1><H2>The request could not be satisfied.</H2>Request blocked. We can't connect to the server.</HTML>`
	tests := []struct {
		name   string
		status int
		body   string
		code   model.Code
		sent   int // requests for two calls
	}{
		{"firewall page", 403, page, model.CodeRateLimited, 1},
		{"too many requests", 429, "", model.CodeRateLimited, 1},
		{"bad key", 403, "", model.CodeUnauthorized, 2},
		{"bad key with a body", 403, `{"error":"forbidden"}`, model.CodeUnauthorized, 2},
		{"unauthorized", 401, "", model.CodeUnauthorized, 2},
		{"outage that mentions a block", 500, page, model.CodePlatform, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, a := newClient(t, func(*http.Request, string) (int, string) { return tt.status, tt.body })
			for _, id := range []string{"7", "8"} {
				_, err := c.Project(context.Background(), id)
				if model.CodeOf(err) != tt.code || strings.Contains(err.Error(), "secret") {
					t.Errorf("err = %v", err)
				}
			}
			if len(a.requests) != tt.sent {
				t.Errorf("%d requests, want %d", len(a.requests), tt.sent)
			}
		})
	}
}

func TestOpenAsksAgainForAStaleURL(t *testing.T) {
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/new" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = io.WriteString(w, "jar bytes")
	}))
	defer cdn.Close()

	for _, tt := range []struct {
		name, fresh string
		code        model.Code
	}{
		{"moved", "/new", ""},
		{"gone", "/old", model.CodePlatform},
	} {
		t.Run(tt.name, func(t *testing.T) {
			at := func(id int, path string) file {
				f := fileOf(t, id, 7, 1)
				f.DownloadURL = cdn.URL + path
				return f
			}
			c, a := newClient(t, func(r *http.Request, _ string) (int, string) {
				switch r.URL.Path {
				case "/v1/mods":
					return 200, data([]mod{modOf(t, 7, 6, "m")})
				case "/v1/mods/files":
					return 200, data([]file{at(1, "/old"), at(2, "/new")})
				}
				return 200, data(at(1, tt.fresh))
			})
			var refs []model.FileRef
			for _, id := range []string{"1", "2"} {
				var f model.FileRef
				f.Source, f.ProjectID, f.FileID = model.CurseForge, "7", id
				refs = append(refs, f)
			}
			c.Prepare(context.Background(), refs)
			body, err := c.Open(context.Background(), refs[0])
			if (err != nil) != (tt.code != "") || err != nil && model.CodeOf(err) != tt.code {
				t.Fatalf("err = %v", err)
			}
			if body != nil {
				_ = body.Close()
			}
			if want := []string{"POST /v1/mods/files", "POST /v1/mods", "GET /v1/mods/7/files/1"}; !slices.Equal(a.requests, want) {
				t.Errorf("asked %v, want %v", a.requests, want)
			}
		})
	}
}
