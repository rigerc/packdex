package main

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/catalog"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

type fakeReleases map[string][]platform.Release

func (f fakeReleases) Releases(_ context.Context, id string, _ platform.Filter) ([]platform.Release, error) {
	if id == "broken" {
		return nil, errors.New("boom")
	}
	return f[id], nil
}

type fakeLookup struct{}

func (fakeLookup) Lookup(_ context.Context, ref catalog.Ref) (catalog.Identity, error) {
	if ref.Value == "unknown" {
		return catalog.Identity{}, &model.Error{Code: model.CodeNotFound, Message: "unknown", Hint: "", Entries: nil, Err: nil}
	}
	id := catalog.Identity{ModDexID: 1, ModrinthID: ref.Value, CurseForgeID: ref.Value, Slug: "", Name: "", Type: model.TypeMod}
	if ref.Value == "modrinth-only" {
		id.CurseForgeID = ""
	}
	return id, nil
}

func release(size int64, sha1, name string) platform.Release {
	var r platform.Release
	r.File.Size, r.File.Hashes.SHA1, r.File.Filename, r.Version = size, sha1, name, "1.0"
	return r
}

func TestCheckCounts(t *testing.T) {
	ids := []string{"same", "differs", "absent", "two", "unknown", "modrinth-only", "broken"}
	s := services{
		modrinth: fakeReleases{
			"same": {release(1, "a", "a.jar")}, "differs": {release(1, "a", "a.jar")},
			"absent": {release(1, "a", "a.jar")}, "two": {release(1, "a", "a.jar")},
		},
		curseforge: fakeReleases{
			"same": {release(1, "a", "a.jar")}, "differs": {release(1, "b", "a.jar")},
			"absent": {release(2, "a", "a.jar")}, "two": {release(1, "a", "a.jar"), release(1, "b", "a.jar")},
		},
		lookup: fakeLookup{},
		page: func(_ context.Context, offset int) ([]string, error) {
			return ids[min(offset, len(ids)):], nil
		},
	}
	got, err := s.check(t.Context(), 200, 0, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	want := tally{correct: 1, wrong: 1, pending: 1, none: 1, skipped: 2, failed: 1}
	if got != want {
		t.Errorf("tally = %+v, want %+v", got, want)
	}
}

func TestRunNeedsKey(t *testing.T) {
	err := run(t.Context(), nil, func(string) string { return "" }, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "CURSEFORGE_API_KEY") {
		t.Fatalf("err = %v", err)
	}
}

func TestRunRejectsBadFlags(t *testing.T) {
	if err := run(t.Context(), []string{"-n", "0"}, func(string) string { return "key" }, io.Discard); err == nil {
		t.Fatal("want an error for -n 0")
	}
}
