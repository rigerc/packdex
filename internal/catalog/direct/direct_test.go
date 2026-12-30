package direct_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/rigerc/packdex/internal/catalog"
	"github.com/rigerc/packdex/internal/catalog/direct"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

// fake implements the methods the catalog uses; the embedded interface panics
// on any other, such as a download.
type fake struct {
	platform.Platform
	source   model.Source
	projects []platform.Project
	releases []platform.Release
	err      error
}

func (f *fake) Name() model.Source { return f.source }

func (f *fake) Project(_ context.Context, ref string) (platform.Project, error) {
	if f.err != nil {
		return platform.Project{}, f.err
	}
	for _, p := range f.projects {
		if p.ID == ref || p.Slug == ref {
			return p, nil
		}
	}
	return platform.Project{}, coded(model.CodeNotFound)
}

func (f *fake) Search(context.Context, platform.Query) ([]platform.Project, error) {
	return f.projects, f.err
}

func (f *fake) Releases(context.Context, string, platform.Filter) ([]platform.Release, error) {
	return f.releases, f.err
}

func coded(code model.Code) error {
	return &model.Error{Code: code, Message: string(code), Hint: "", Entries: nil, Err: nil}
}

func project(source model.Source, id, slug string) platform.Project {
	return platform.Project{
		Source: source, ID: id, Slug: slug, Name: slug, Summary: "about " + slug, Type: model.TypeMod, Side: "",
		License: string(source) + "-license", PageURL: "https://example.test/" + id, Downloads: 0, Archived: false, Distribution: nil,
		IconURL: "https://example.test/" + id + ".png", Categories: nil,
	}
}

func both() (*fake, *fake) {
	mr := &fake{Platform: nil, source: model.Modrinth, releases: nil, err: nil, projects: []platform.Project{
		project(model.Modrinth, "AAAA", "sodium"), project(model.Modrinth, "BBBB", "iris"),
	}}
	cf := &fake{Platform: nil, source: model.CurseForge, releases: nil, err: nil, projects: []platform.Project{
		project(model.CurseForge, "1", "sodium"), project(model.CurseForge, "2", "jei"),
	}}
	return mr, cf
}

func build(mr, cf *fake, prefer ...model.Source) *direct.Catalog {
	platforms := map[model.Source]platform.Platform{model.Modrinth: mr}
	if cf != nil {
		platforms[model.CurseForge] = cf
	}
	return direct.New(platforms, prefer)
}

func query(limit int) platform.Query {
	return platform.Query{Text: "so", Type: model.TypeMod, Minecraft: "", Loader: "", Limit: limit}
}

func labels(hits []catalog.Hit) []string {
	var out []string
	for _, h := range hits {
		out = append(out, h.From[0]+":"+h.Identity.Slug)
		if h.Identity.ModrinthID != "" && h.Identity.CurseForgeID != "" {
			out = append(out, "linked!")
		}
	}
	return out
}

func TestSearchMergesWithoutLinking(t *testing.T) {
	mr, cf := both()
	hits, err := build(mr, cf).Search(context.Background(), query(3))
	want := []string{"modrinth:sodium", "curseforge:sodium", "modrinth:iris"}
	if err != nil || !slices.Equal(labels(hits), want) {
		t.Fatalf("hits = %v, %v", labels(hits), err)
	}
}

func TestSearchSurvivesOnePlatform(t *testing.T) {
	for _, tc := range []struct {
		code     model.Code
		warnings int
	}{{model.CodeKeyMissing, 0}, {model.CodeNetwork, 1}} {
		mr, cf := both()
		cf.err = coded(tc.code)
		c := build(mr, cf)
		for range 2 {
			hits, err := c.Search(context.Background(), query(0))
			if err != nil || len(hits) != 2 {
				t.Fatalf("%s: hits = %v, %v", tc.code, labels(hits), err)
			}
		}
		if len(c.Warnings()) != tc.warnings {
			t.Errorf("%s: warnings = %+v", tc.code, c.Warnings())
		}
	}
}

func TestSearchFailures(t *testing.T) {
	mr, cf := both()
	mr.err, cf.err = coded(model.CodeKeyMissing), coded(model.CodeNetwork)
	if _, err := build(mr, cf).Search(context.Background(), query(0)); model.CodeOf(err) != model.CodeNetwork {
		t.Errorf("err = %v", err)
	}
	cf.err = coded(model.CodeKeyMissing)
	if _, err := build(mr, cf).Search(context.Background(), query(0)); model.CodeOf(err) != model.CodeKeyMissing {
		t.Errorf("err = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := build(mr, cf).Search(ctx, query(0)); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
}

func TestLookup(t *testing.T) {
	tests := []struct {
		name   string
		ref    catalog.Ref
		prefer []model.Source
		mrErr  model.Code
		cfErr  model.Code
		want   string // modrinth ID, then CurseForge ID
		code   model.Code
	}{
		{"bare slug takes the first preferred", catalog.Ref{Source: "", Value: "sodium", Type: ""}, nil, "", "", "AAAA/", ""},
		{"preference order", catalog.Ref{Source: "", Value: "sodium", Type: ""}, []model.Source{model.CurseForge, model.Modrinth}, "", "", "/1", ""},
		{"second platform", catalog.Ref{Source: "", Value: "jei", Type: ""}, nil, "", "", "/2", ""},
		{"named platform only", catalog.Ref{Source: model.Modrinth, Value: "jei", Type: ""}, nil, "", "", "", model.CodeNotFound},
		{"keyless is skipped", catalog.Ref{Source: "", Value: "jei", Type: ""}, nil, "", model.CodeKeyMissing, "", model.CodeNotFound},
		{"named keyless platform", catalog.Ref{Source: model.CurseForge, Value: "jei", Type: ""}, nil, "", model.CodeKeyMissing, "", model.CodeKeyMissing},
		{"outage does not switch project", catalog.Ref{Source: "", Value: "sodium", Type: ""}, nil, model.CodeNetwork, "", "", model.CodeNetwork},
		{"other type", catalog.Ref{Source: "", Value: "sodium", Type: model.TypeShader}, nil, "", "", "", model.CodeNotFound},
		{"other source", catalog.Ref{Source: model.GitHub, Value: "a/b", Type: ""}, nil, "", "", "", model.CodeNotFound},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			mr, cf := both()
			if tc.mrErr != "" {
				mr.err = coded(tc.mrErr)
			}
			if tc.cfErr != "" {
				cf.err = coded(tc.cfErr)
			}
			got, err := build(mr, cf, tc.prefer...).Lookup(context.Background(), tc.ref)
			if tc.code != "" {
				if model.CodeOf(err) != tc.code {
					t.Fatalf("err = %v", err)
				}
				return
			}
			if err != nil || got.ModrinthID+"/"+got.CurseForgeID != tc.want || got.ModDexID != 0 {
				t.Fatalf("got %+v, %v", got, err)
			}
		})
	}
}

func TestCounterparts(t *testing.T) {
	mr, cf := both()
	when := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var release platform.Release
	release.File.FileID, release.Version, release.Published = "9", "1.0", when
	cf.releases = []platform.Release{release}
	c := build(mr, cf)
	known := catalog.Identity{ModDexID: 0, ModrinthID: "AAAA", CurseForgeID: "1", Slug: "a", Name: "a", Type: model.TypeMod}
	unknown := known
	unknown.CurseForgeID = ""
	var f platform.Filter

	got, err := c.Counterparts(context.Background(), known, model.CurseForge, f)
	if err != nil || !got.Complete || len(got.Items) != 1 || got.Items[0].File.FileID != "9" || got.Items[0].Published != when {
		t.Fatalf("known = %+v, %v", got, err)
	}
	got, err = c.Counterparts(context.Background(), unknown, model.CurseForge, f)
	if err != nil || got.Complete || len(got.Items) != 0 {
		t.Fatalf("unknown = %+v, %v", got, err)
	}
	got, err = build(mr, nil).Counterparts(context.Background(), known, model.CurseForge, f)
	if err != nil || got.Complete {
		t.Fatalf("no platform = %+v, %v", got, err)
	}
	cf.err = coded(model.CodeKeyMissing)
	got, err = c.Counterparts(context.Background(), known, model.CurseForge, f)
	if err != nil || got.Complete {
		t.Fatalf("keyless = %+v, %v", got, err)
	}
	cf.err = coded(model.CodeNetwork)
	got, err = c.Counterparts(context.Background(), known, model.CurseForge, f)
	if model.CodeOf(err) != model.CodeNetwork || got.Complete {
		t.Fatalf("down = %+v, %v", got, err)
	}
}

func TestInfo(t *testing.T) {
	mr, cf := both()
	cf.projects[0].Archived = true
	c := build(mr, cf)
	id := catalog.Identity{ModDexID: 0, ModrinthID: "AAAA", CurseForgeID: "1", Slug: "", Name: "", Type: ""}
	info, err := c.Info(context.Background(), id)
	if err != nil || info.License != "modrinth-license" || !info.Archived || info.ModDexAvailable || info.Rating != nil ||
		len(info.PageURLs) != 2 || info.Identity.Name != "sodium" ||
		info.IconURL != "https://example.test/AAAA.png" {
		t.Fatalf("info = %+v, %v", info, err)
	}
	mr.err = coded(model.CodeNetwork)
	info, err = c.Info(context.Background(), id)
	if err != nil || info.License != "curseforge-license" || info.IconURL != "https://example.test/1.png" {
		t.Fatalf("one down = %+v, %v", info, err)
	}
	cf.err = coded(model.CodeKeyMissing)
	if _, err := c.Info(context.Background(), id); model.CodeOf(err) != model.CodeNetwork {
		t.Fatalf("both down: %v", err)
	}
	var empty catalog.Identity
	if _, err := c.Info(context.Background(), empty); model.CodeOf(err) != model.CodeNotFound {
		t.Fatalf("no IDs: %v", err)
	}
}
