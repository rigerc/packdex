package modrinth

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

// remote is a small Modrinth: projects a and b, with versions va and vb. It
// records the paths asked for.
func remote(t *testing.T, paths *[]string) *Client {
	t.Helper()
	project := func(id, slug, kind string) string {
		return `{"id":"` + id + `","slug":"` + slug + `","project_type":"` + kind + `","updated":"1"}`
	}
	version := func(id string) string {
		return `{"id":"v` + id + `","project_id":"` + id + `","files":[{"filename":"` + id + `.jar","hashes":{"sha1":"` + id + `"}}],` +
			`"dependencies":[{"version_id":"vb","dependency_type":"required"}]}`
	}
	bulk := func(w http.ResponseWriter, r *http.Request, known map[string]string) {
		var ids, found []string
		if err := json.Unmarshal([]byte(r.URL.Query().Get("ids")), &ids); err != nil {
			t.Error(err)
		}
		for _, id := range ids {
			if body, ok := known[id]; ok {
				found = append(found, body)
			}
		}
		reply(t, w, []byte("["+strings.Join(found, ",")+"]"))
	}
	projects := map[string]string{"a": project("a", "alpha", "mod"), "b": project("b", "beta", "mod"), "pack": project("pack", "pack", "modpack")}
	projects["alpha"], projects["beta"] = projects["a"], projects["b"]
	versions := map[string]string{"va": version("a"), "vb": version("b")}
	return serve(t, func(w http.ResponseWriter, r *http.Request) {
		*paths = append(*paths, r.URL.Path)
		last := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		switch {
		case r.URL.Path == "/projects":
			bulk(w, r, projects)
		case r.URL.Path == "/versions":
			bulk(w, r, versions)
		case r.URL.Path == "/version_files":
			reply(t, w, []byte(`{"a":`+versions["va"]+`}`))
		case strings.Contains(r.URL.Path, "/version/") && versions[last] != "" && !strings.HasPrefix(r.URL.Path, "/project/wrong"):
			reply(t, w, []byte(versions[last]))
		case strings.HasPrefix(r.URL.Path, "/project/") && projects[last] != "":
			reply(t, w, []byte(projects[last]))
		default:
			http.NotFound(w, r)
		}
	})
}

func TestWarm(t *testing.T) {
	var paths []string
	c := remote(t, &paths)
	ctx := context.Background()
	known, unknown := model.Hashes{SHA1: "a", SHA512: "", Fingerprint: 0}, model.Hashes{SHA1: "x", SHA512: "", Fingerprint: 0}
	platform.Warm(ctx, c, platform.Needs{
		Projects: []string{"alpha", "b", "b", "", "pack"}, Releases: []string{"va", "vb", "gone"}, Hashes: []model.Hashes{known, unknown},
	})
	if want := []string{"/projects", "/versions", "/version_files"}; !slices.Equal(paths, want) {
		t.Fatalf("warming asked %v, want %v", paths, want)
	}

	paths = nil
	for _, ref := range []string{"a", "alpha", "b", "beta"} {
		if p, err := c.Project(ctx, ref); err != nil || p.ID != ref[:1] {
			t.Errorf("Project(%s) = %+v, %v", ref, p, err)
		}
	}
	for _, project := range []string{"", "a"} {
		r, err := c.Release(ctx, project, "va")
		if err != nil || r.File.Filename != "a.jar" || len(r.Dependencies) != 1 || r.Dependencies[0].ProjectID != "b" {
			t.Errorf("Release(%q) = %+v, %v", project, r, err)
		}
	}
	for range 2 {
		if found, err := c.ByHash(ctx, []model.Hashes{known, unknown}); err != nil || len(found) != 1 || found[known].File.FileID != "va" {
			t.Errorf("ByHash = %+v, %v", found, err)
		}
	}
	platform.Warm(ctx, c, platform.Needs{Projects: []string{"a", "beta"}, Releases: []string{"va", "vb"}, Hashes: []model.Hashes{known, unknown}})
	if len(paths) != 0 {
		t.Errorf("asked again: %v", paths)
	}

	// What the bulk answer leaves out is asked for, to tell why.
	if _, err := c.Project(ctx, "pack"); model.CodeOf(err) != model.CodeNoVersion {
		t.Errorf("a modpack: %v", err)
	}
	if _, err := c.Release(ctx, "", "gone"); model.CodeOf(err) != model.CodeNotFound {
		t.Errorf("a missing version: %v", err)
	}
	// A version is not accepted for another project than its own.
	if _, err := c.Release(ctx, "wrong", "va"); model.CodeOf(err) != model.CodeNotFound {
		t.Errorf("a version of another project: %v", err)
	}
}

func TestWarmLeavesFailuresToTheRequest(t *testing.T) {
	calls := 0
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) { calls++; w.WriteHeader(http.StatusInternalServerError) })
	ctx := context.Background()
	for _, n := range []platform.Needs{
		{Projects: []string{"a", "b"}, Releases: []string{"va", "vb"}, Hashes: nil},
		{Projects: []string{"a"}, Releases: []string{"va", "vb"}, Hashes: nil},
	} {
		calls = 0
		c.Warm(ctx, n)
		if calls != 1 {
			t.Errorf("%d requests, want to stop after the first failure", calls)
		}
	}
	if _, err := c.Project(ctx, "a"); model.CodeOf(err) != model.CodePlatform {
		t.Errorf("got %v", err)
	}
}

func TestMemoNameClash(t *testing.T) {
	m := newMemo()
	add := func(id, slug string) {
		var p platform.Project
		p.ID, p.Slug = id, slug
		m.addProject(p, &apiProject{})
	}
	add("sodium", "other")
	if _, ok := m.project("sodium"); !ok {
		t.Error("an ID is not found")
	}
	add("AANobbMI", "sodium")
	if p, ok := m.project("sodium"); ok {
		t.Errorf("an ID that is also a slug gave %+v", p)
	}
	if p, ok := m.project("AANobbMI"); !ok || p.Slug != "sodium" {
		t.Errorf("got %+v %v", p, ok)
	}
}
