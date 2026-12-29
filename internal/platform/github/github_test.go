package github

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/httpx"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

// TLS, because credentials are not sent over plain HTTP.
func serve(t *testing.T, token string, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	return New(httpx.New(httpx.Options{
		UserAgent: "test", Timeout: 0, Retries: -1, MaxRetryAfter: 0, PerMinute: 0, CacheDir: "",
		Transport: srv.Client().Transport, Sleep: nil, Now: nil,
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

func file(url string) model.FileRef {
	return model.FileRef{
		Source: model.GitHub, ProjectID: "", FileID: "", Repo: "", Tag: "", Path: "", Filename: "a.jar",
		Size: 3, Hashes: model.Hashes{SHA1: "", SHA512: "", Fingerprint: 0}, URL: url, Distribution: nil,
	}
}

func TestNewDefaults(t *testing.T) {
	c := New(nil, "", "")
	if c.base != defaultBaseURL || c.Name() != model.GitHub {
		t.Fatalf("base %q, name %q", c.base, c.Name())
	}
}

func TestProject(t *testing.T) {
	c := serve(t, "secret", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Errorf("authorization %q", got)
		}
		if r.URL.Path != "/repos/gnembon/fabric-carpet" {
			http.NotFound(w, r)
			return
		}
		reply(t, w, fixture(t, "repo.json"))
	})
	ctx := context.Background()
	p, err := c.Project(ctx, "gnembon/fabric-carpet")
	if err != nil {
		t.Fatal(err)
	}
	if p.ID != "gnembon/fabric-carpet" || p.Slug != "fabric-carpet" || p.License != "MIT" || p.Type != model.TypeMod {
		t.Fatalf("project %+v", p)
	}
	all, err := c.Projects(ctx, []string{"gnembon/fabric-carpet", "no/such"})
	if err != nil || len(all) != 1 {
		t.Fatalf("%v, %v", all, err)
	}
	for _, ref := range []string{"", "plain", "a/..", "a/b/c", "a/b?x=1"} {
		if _, err := c.Project(ctx, ref); model.CodeOf(err) != model.CodeNotFound {
			t.Errorf("Project(%q) = %v", ref, err)
		}
	}
}

func TestReleasesAndOpen(t *testing.T) {
	c := serve(t, "", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("unexpected authorization")
		}
		if r.URL.Path == "/download" {
			reply(t, w, []byte("jar"))
			return
		}
		reply(t, w, fixture(t, "releases.json"))
	})
	ctx := context.Background()
	got, err := c.Releases(ctx, "gnembon/fabric-carpet",
		platform.Filter{Minecraft: "1.21.1", Loaders: []string{"neoforge"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Version != "v26.4.1" {
		t.Fatalf("got %+v", got)
	}
	f := got[0].File
	if f.FileID != "v26.4.1" || f.Tag != "v26.4.1" || f.Repo != "gnembon/fabric-carpet" || f.Size != 1723755 ||
		f.Hashes.SHA512 != "" || !strings.HasPrefix(f.URL, "https://github.com/") {
		t.Fatalf("file %+v", f)
	}
	body, err := c.Open(ctx, file(c.base+"/download"))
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

func asset(name string) string {
	return `{"name":"` + name + `","size":1,"state":"uploaded","browser_download_url":"https://github.com/o/r/` + name + `"}`
}

func release(tag, extra string, assets ...string) string {
	return `{"tag_name":"` + tag + `",` + extra + `"assets":[` + strings.Join(assets, ",") + `]}`
}

func TestPick(t *testing.T) {
	releases := map[string]string{
		"plain": release("plain", "", asset("m.jar"), asset("m-sources.jar"), asset("m-dev.jar"),
			asset("m-javadoc.jar"), asset("notes.txt")),
		"two":  release("two", "", asset("m-fabric.jar"), asset("m-neoforge.jar")),
		"none": release("none", "", asset("m.zip")),
		"bare": release("bare", ""),
		"evil": release("evil", "", `{"name":"m.jar","browser_download_url":"https://example.com/m.jar"}`),
		"a/b+": release("a/b+", "", asset("m.jar")),
	}
	c := serve(t, "", func(w http.ResponseWriter, r *http.Request) {
		tag, ok := strings.CutPrefix(r.URL.Path, "/repos/o/r/releases/tags/")
		if body, found := releases[tag]; ok && found {
			reply(t, w, []byte(body))
			return
		}
		http.NotFound(w, r)
	})
	tests := []struct {
		name, tag, glob, want string
		code                  model.Code
		mention               string
	}{
		{"single jar", "plain", "", "m.jar", "", ""},
		{"glob reaches sources", "plain", "*-sources.jar", "m-sources.jar", "", ""},
		{"glob picks one", "two", "*neoforge*", "m-neoforge.jar", "", ""},
		{"escaped tag", "a/b+", "", "m.jar", "", ""},
		{"several jars", "two", "", "", model.CodeAmbiguous, "m-fabric.jar"},
		{"several matches", "two", "m-*", "", model.CodeAmbiguous, "m-neoforge.jar"},
		{"no jar", "none", "", "", model.CodeNoVersion, "m.zip"},
		{"no match", "two", "x*", "", model.CodeNoVersion, "m-fabric.jar"},
		{"no assets", "bare", "", "", model.CodeNoVersion, "no assets"},
		{"bad glob", "two", "[", "", model.CodeManifestInvalid, ""},
		{"foreign host", "evil", "", "", model.CodePlatform, ""},
		{"unknown tag", "nope", "", "", model.CodeNotFound, ""},
		{"dot tag", "..", "", "", model.CodeNotFound, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := c.Pick(context.Background(), "o/r", tt.tag, tt.glob, "")
			if tt.code == "" {
				if err != nil || got.File.Filename != tt.want {
					t.Fatalf("%q, %v", got.File.Filename, err)
				}
				return
			}
			var coded *model.Error
			if !errors.As(err, &coded) || coded.Code != tt.code ||
				!strings.Contains(coded.Message+coded.Hint, tt.mention) {
				t.Fatalf("err = %#v", err)
			}
		})
	}
	if got, err := c.Release(context.Background(), "o/r", "plain"); err != nil || got.File.Filename != "m.jar" {
		t.Fatalf("%+v, %v", got, err)
	}
}

func TestPickByChannel(t *testing.T) {
	// A full first page forces a second request.
	old := release("old", `"published_at":"2025-01-01T00:00:00Z",`, asset("old.jar"))
	page := "[" + strings.Repeat(old+",", perPage-1) + old + "]"
	newer := "[" + release("draft", `"draft":true,"published_at":"2026-09-01T00:00:00Z",`, asset("d.jar")) + "," +
		release("stable", `"published_at":"2026-01-01T00:00:00Z",`, asset("s.jar")) + "," +
		release("pre", `"prerelease":true,"published_at":"2026-02-01T00:00:00Z",`, asset("p.jar")) + "]"
	c := serve(t, "", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "1" {
			reply(t, w, []byte(page))
			return
		}
		reply(t, w, []byte(newer))
	})
	for channel, want := range map[model.Channel]string{
		"": "stable", model.ChannelRelease: "stable", model.ChannelBeta: "pre", model.ChannelAlpha: "pre",
	} {
		got, err := c.Pick(context.Background(), "o/r", "", "", channel)
		if err != nil || got.Version != want {
			t.Errorf("channel %q: %q, %v", channel, got.Version, err)
		}
	}
}

func TestPickNoRelease(t *testing.T) {
	c := serve(t, "", func(w http.ResponseWriter, _ *http.Request) {
		reply(t, w, []byte("["+release("pre", `"prerelease":true,`, asset("p.jar"))+"]"))
	})
	_, err := c.Pick(context.Background(), "o/r", "", "", "")
	if model.CodeOf(err) != model.CodeNoVersion {
		t.Fatalf("err = %v", err)
	}
}

func TestUnsupported(t *testing.T) {
	c := New(nil, "", "")
	_, searchErr := c.Search(context.Background(), platform.Query{
		Text: "", Type: "", Minecraft: "", Loader: "", Limit: 0,
	})
	_, hashErr := c.ByHash(context.Background(), nil)
	if !errors.Is(searchErr, platform.ErrUnsupported) || !errors.Is(hashErr, platform.ErrUnsupported) {
		t.Fatalf("%v, %v", searchErr, hashErr)
	}
}

func TestStatusMapping(t *testing.T) {
	tests := []struct {
		name, token, body string
		status            int
		want              model.Code
		hint              string
	}{
		{"missing", "", "", http.StatusNotFound, model.CodeNotFound, "GITHUB_TOKEN"},
		{"bad token", "secret", "", http.StatusUnauthorized, model.CodeUnauthorized, "GITHUB_TOKEN"},
		{"forbidden", "secret", `{"message":"nope"}`, http.StatusForbidden, model.CodeUnauthorized, "access"},
		{"primary limit", "", `{"message":"API rate limit exceeded"}`, http.StatusForbidden, model.CodeRateLimited, "GITHUB_TOKEN"},
		{"too many", "secret", "", http.StatusTooManyRequests, model.CodeRateLimited, "Wait"},
		{"server", "", "", http.StatusInternalServerError, model.CodePlatform, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := serve(t, tt.token, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				reply(t, w, []byte(tt.body))
			})
			_, apiErr := c.Releases(context.Background(), "o/r", platform.Filter{Minecraft: "", Loaders: nil})
			_, openErr := c.Open(context.Background(), file(c.base+"/a.jar"))
			for _, err := range []error{apiErr, openErr} {
				var coded *model.Error
				if !errors.As(err, &coded) || coded.Code != tt.want || !strings.Contains(coded.Hint, tt.hint) {
					t.Errorf("err = %#v", err)
				}
				if err != nil && strings.Contains(err.Error(), "secret") {
					t.Errorf("token in %v", err)
				}
			}
		})
	}
}
