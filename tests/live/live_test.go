//go:build live

// Package live calls the real services with read-only GETs, to notice contract
// changes. Run it with: go test -tags live ./tests/live
package live

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/rigerc/packdex/internal/catalog"
	"github.com/rigerc/packdex/internal/catalog/moddex"
	"github.com/rigerc/packdex/internal/httpx"
	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
	"github.com/rigerc/packdex/internal/platform/curseforge"
	"github.com/rigerc/packdex/internal/platform/github"
	"github.com/rigerc/packdex/internal/platform/modrinth"
)

func client() *httpx.Client {
	return httpx.New(httpx.Options{
		UserAgent: "packdex/live-tests", Timeout: 0, Retries: 1, MaxRetryAfter: 0,
		PerMinute: 30, CacheDir: "", Transport: nil, Sleep: nil, Now: nil,
	})
}

func timeout(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	t.Cleanup(cancel)
	return ctx
}

// checkPlatform looks up a long-lived NeoForge mod and one of its files.
func checkPlatform(t *testing.T, p platform.Platform, ref string) {
	t.Helper()
	ctx := timeout(t)
	project, err := p.Project(ctx, ref)
	if err != nil {
		t.Fatalf("Project(%q): %v", ref, err)
	}
	if project.ID == "" || project.Slug == "" || project.Name == "" {
		t.Fatalf("Project(%q) lacks fields: %+v", ref, project)
	}
	releases, err := p.Releases(ctx, project.ID, platform.Filter{Minecraft: "1.21.1", Loaders: []string{model.LoaderNeoForge}})
	if err != nil {
		t.Fatalf("Releases: %v", err)
	}
	if len(releases) == 0 {
		t.Fatal("no NeoForge 1.21.1 releases")
	}
	f := releases[0].File
	if f.FileID == "" || f.Filename == "" || f.Size <= 0 || f.Hashes.SHA1 == "" {
		t.Errorf("release file lacks fields: %+v", f)
	}
}

func TestModrinth(t *testing.T) {
	checkPlatform(t, modrinth.New(client(), "", os.Getenv("MODRINTH_TOKEN")), "jei")
}

func TestCurseForge(t *testing.T) {
	key := os.Getenv("CURSEFORGE_API_KEY")
	if key == "" {
		t.Skip("CURSEFORGE_API_KEY is not set")
	}
	checkPlatform(t, curseforge.New(client(), "", key), "jei")
}

func TestModDex(t *testing.T) {
	c := moddex.New(client(), "", os.Getenv("MODDEX_TOKEN"))
	c.Version = "live-tests"
	ctx := timeout(t)
	id, err := c.Lookup(ctx, catalog.Ref{Source: model.Modrinth, Value: "jei", Type: model.TypeMod})
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	if id.ModrinthID == "" || id.CurseForgeID == "" {
		t.Errorf("Lookup lacks a platform ID: %+v", id)
	}
	info, err := c.Info(ctx, id)
	if err != nil {
		t.Fatalf("Info: %v", err)
	}
	if !info.ModDexAvailable || info.Identity.Name == "" {
		t.Errorf("Info lacks fields: %+v", info)
	}
}

func TestGitHub(t *testing.T) {
	c := github.New(client(), "", os.Getenv("GITHUB_TOKEN"))
	releases, err := c.Releases(timeout(t), "neoforged/ModDevGradle", platform.Filter{Minecraft: "", Loaders: nil})
	if err != nil {
		t.Fatalf("Releases: %v", err)
	}
	// Releases keeps only those with one jar, so an empty list is not an error.
	for _, r := range releases {
		if r.File.URL == "" || r.File.Filename == "" {
			t.Errorf("release file lacks fields: %+v", r.File)
		}
	}
}

// TestLoaderLists reads the version lists that init uses, and compares the pinned
// installers with the newest.
func TestLoaderLists(t *testing.T) {
	c := loader.New(client(), loader.Endpoints{NeoForge: "", Fabric: "", Quilt: ""})
	for _, l := range loader.All() {
		version, err := c.Latest(timeout(t), l.Name(), "1.21.1")
		if err != nil || !l.ValidVersion(version) {
			t.Errorf("%s: %q, %v", l.Name(), version, err)
		}
	}
	for url, pinned := range map[string]string{
		"https://meta.fabricmc.net/v2/versions/installer": loader.FabricInstaller,
		"https://meta.quiltmc.org/v3/versions/installer":  loader.QuiltInstaller,
	} {
		found, err := httpx.DoJSON[[]struct {
			Version string `json:"version"`
		}](timeout(t), client(), httpx.Request{Method: "GET", URL: url})
		if err != nil || len(found) == 0 {
			t.Errorf("%s: %v", url, err)
		} else if found[0].Version != pinned {
			t.Errorf("%s: %s is out, packdex pins %s", url, found[0].Version, pinned)
		}
	}
}
