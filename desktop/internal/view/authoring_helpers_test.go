package view

import (
	"slices"
	"testing"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/httpx"
	"github.com/rigerc/packdex/internal/model"
)

func TestEditRequestNamesOnlyWhatChanged(t *testing.T) {
	e := app.ListEntry{Key: "sodium", Side: model.SideClient, Optional: false, Channel: model.ChannelBeta}
	if _, changed := editRequest(e, "client", "beta", false); changed {
		t.Error("nothing changed, yet a request")
	}
	q, changed := editRequest(e, "as detected", "as the pack says", true)
	if !changed || q.Side == nil || *q.Side != "" || q.Channel == nil || *q.Channel != "" || q.Optional == nil || !*q.Optional {
		t.Errorf("request = %+v", q)
	}
	q, _ = editRequest(e, "server", "beta", false)
	if q.Side == nil || *q.Side != model.SideServer || q.Channel != nil || q.Optional != nil {
		t.Errorf("request = %+v", q)
	}
	// What the dialog starts from is what it maps back to.
	for _, side := range []model.Side{"", model.SideBoth, model.SideClient, model.SideServer} {
		if got := sideOfChoice(sideChoice(side)); got != side {
			t.Errorf("side %q came back %q", side, got)
		}
	}
	for _, c := range []model.Channel{"", model.ChannelRelease, model.ChannelBeta, model.ChannelAlpha} {
		if got := channelOfChoice(channelChoice(c)); got != c {
			t.Errorf("channel %q came back %q", c, got)
		}
	}
}

func TestPackRequest(t *testing.T) {
	ov := app.OverviewResult{Name: "Pack", Version: "1", Summary: "About"}
	q, msg := packRequest(ov, " Pack ", "2", "About")
	if msg != "" || q.Name != nil || q.Summary != nil || q.Version == nil || *q.Version != "2" {
		t.Errorf("request = %+v, %q", q, msg)
	}
	q, msg = packRequest(ov, "Pack", "1", "")
	if msg != "" || q.Summary == nil || *q.Summary != "" {
		t.Errorf("clearing the summary: %+v, %q", q, msg)
	}
	for name, v := range map[string][3]string{
		"no name":      {"  ", "1", ""},
		"long name":    {string(make([]rune, 101)), "1", ""},
		"no version":   {"Pack", "", ""},
		"long summary": {"Pack", "1", string(make([]byte, 257))},
	} {
		// The runes of make([]rune, n) are NULs: long enough, and not blank to TrimSpace.
		if _, msg := packRequest(ov, v[0], v[1], v[2]); msg == "" {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestVersionsRequestLeavesTheCurrentMinecraftOut(t *testing.T) {
	ov := app.OverviewResult{Minecraft: "1.21.1"}
	if q := versionsRequest(ov, "1.21.1", app.LatestLoader, true); q.Minecraft != "" || q.LoaderVersion != app.LatestLoader || !q.DropMissing {
		t.Errorf("same: %+v", q)
	}
	if q := versionsRequest(ov, "1.21.4", "21.4.9", false); q.Minecraft != "1.21.4" || q.LoaderVersion != "21.4.9" || q.DropMissing {
		t.Errorf("new: %+v", q)
	}
	if got := withCurrent("1.21.1", []string{"1.21.4", "1.21.1", "1.20.1"}); !slices.Equal(got, []string{"1.21.1", "1.21.4", "1.20.1"}) {
		t.Errorf("withCurrent = %v", got)
	}
	if got := withCurrent("1.21.1", nil); !slices.Equal(got, []string{"1.21.1"}) {
		t.Errorf("withCurrent without a list = %v", got)
	}
}

func TestSearchResultHelpers(t *testing.T) {
	for _, c := range []struct {
		hit  app.SearchHit
		want string
	}{
		{app.SearchHit{ModrinthID: "AAAAAAAA", CurseForgeID: "33", Slug: "jei"}, "mr:AAAAAAAA"},
		{app.SearchHit{CurseForgeID: "33", Slug: "jei"}, "cf:33"},
		{app.SearchHit{Slug: "jei"}, "jei"},
	} {
		if got := hitRef(c.hit); got != c.want {
			t.Errorf("hitRef(%+v) = %q, want %q", c.hit, got, c.want)
		}
	}
	for n, want := range map[int64]string{0: "0", 999: "999", 1_000: "1K", 340_500: "340K", 1_500_000: "1.5M"} {
		if got := count(n); got != want {
			t.Errorf("count(%d) = %q, want %q", n, got, want)
		}
	}
	if got := hitLine(app.SearchHit{From: []string{"modrinth", "curseforge"}, Downloads: 2_000}); got != "Modrinth, CurseForge · 2K downloads" {
		t.Errorf("hitLine = %q", got)
	}
	if got := ratingLine(nil); got != "" {
		t.Errorf("ratingLine(nil) = %q", got)
	}
	r := &app.Rating{Score: 4.5, Count: 7, URL: "https://moddex.gg/x/reviews", Attribution: app.ReviewsAttribution}
	if got := ratingLine(r); got != "★ 4.5 (7) · Reviews from ModDex: https://moddex.gg/x/reviews" {
		t.Errorf("ratingLine = %q", got)
	}
}

func TestPinnable(t *testing.T) {
	for _, c := range []struct {
		e    app.ListEntry
		want bool
	}{
		{app.ListEntry{Locked: true, Source: model.Modrinth}, true},
		{app.ListEntry{Locked: true, Source: model.GitHub}, true},
		{app.ListEntry{Locked: false, Source: model.Modrinth}, false},
		{app.ListEntry{Locked: true, Source: model.URL}, false},
		{app.ListEntry{Locked: true, Source: model.Local}, false},
	} {
		if got := pinnable(c.e); got != c.want {
			t.Errorf("pinnable(%+v) = %t", c.e, got)
		}
	}
}

func TestChoicesReadAsSentences(t *testing.T) {
	for choice, want := range map[string]string{"as detected": "As detected", "both": "Client and server", "client": "Client only"} {
		if got := sideChoiceLabel(choice); got != want {
			t.Errorf("%q reads %q, want %q", choice, got, want)
		}
	}
	if sentence("") != "" || sentence("élan") != "Élan" {
		t.Error("sentence")
	}
}

func TestMergeSearchHitsDedupesAndMerges(t *testing.T) {
	existing := []app.SearchHit{
		{Name: "Sodium", Slug: "sodium", Type: model.TypeMod, ModrinthID: "mr1", From: []string{"modrinth"}, Downloads: 100},
	}
	incoming := []app.SearchHit{
		{Name: "Sodium", Slug: "sodium", Type: model.TypeMod, CurseForgeID: "cf1", From: []string{"curseforge"}, Downloads: 200, Summary: "Fast"},
		{Name: "Iris", Slug: "iris", Type: model.TypeMod, ModrinthID: "mr2", From: []string{"modrinth"}},
	}
	got := mergeSearchHits(existing, incoming)
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2: %+v", len(got), got)
	}
	if got[0].ModrinthID != "mr1" || got[0].CurseForgeID != "cf1" || got[0].Downloads != 200 || got[0].Summary != "Fast" {
		t.Errorf("merged = %+v", got[0])
	}
	if !slices.Equal(got[0].From, []string{"modrinth", "curseforge"}) {
		t.Errorf("from = %v", got[0].From)
	}
	if got[1].Slug != "iris" {
		t.Errorf("second = %+v", got[1])
	}
}

func TestMergeSearchHitsSamePageAndConflicts(t *testing.T) {
	got := mergeSearchHits(nil, []app.SearchHit{
		{Name: "Sodium", Slug: "sodium", Type: model.TypeMod, ModrinthID: "mr1", From: []string{"modrinth"}},
		{Name: "Sodium", Slug: "sodium", Type: model.TypeMod, ModrinthID: "mr1", CurseForgeID: "cf1", From: []string{"curseforge"}},
		{Name: "Other", Slug: "other", Type: model.TypeMod, ModrinthID: "mr2"},
	})
	if len(got) != 2 || got[0].CurseForgeID != "cf1" {
		t.Fatalf("got = %+v", got)
	}
	conflict := mergeSearchHits([]app.SearchHit{{Name: "A", Slug: "a", Type: model.TypeMod, ModrinthID: "mr1"}}, []app.SearchHit{{Name: "B", Slug: "a", Type: model.TypeMod, ModrinthID: "mr2"}})
	if len(conflict) != 2 {
		t.Fatalf("conflicting IDs merged: %+v", conflict)
	}
}

func TestMergeSearchHitsHeuristicNameMatch(t *testing.T) {
	got := mergeSearchHits(
		[]app.SearchHit{{Name: "Sodium Extra", Slug: "", Type: model.TypeMod, ModrinthID: "mr1", From: []string{"modrinth"}}},
		[]app.SearchHit{{Name: "sodium-extra", Slug: "", Type: model.TypeMod, CurseForgeID: "cf1", From: []string{"curseforge"}}},
	)
	if len(got) != 1 || got[0].ModrinthID != "mr1" || got[0].CurseForgeID != "cf1" {
		t.Fatalf("got = %+v", got)
	}
	if bad := mergeSearchHits(nil, []app.SearchHit{
		{Name: "Sodium", Slug: "sodium", Type: model.TypeMod, ModrinthID: "mr1"},
		{Name: "Sodium", Slug: "sodium", Type: model.TypeResourcePack, CurseForgeID: "cf1"},
	}); len(bad) != 2 {
		t.Fatalf("different types merged: %+v", bad)
	}
}

func TestInstalledInPackMatchesIDsAndType(t *testing.T) {
	entries := []app.ListEntry{
		{Key: "sodium", Type: model.TypeMod, ModrinthID: "mr1", CurseForgeID: "cf1"},
		{Key: "canvas", Type: model.TypeResourcePack, ModrinthID: "mr-rp"},
	}
	for _, c := range []struct {
		name string
		hit  app.SearchHit
		typ  model.Type
		want bool
	}{
		{"modrinth match", app.SearchHit{ModrinthID: "mr1"}, model.TypeMod, true},
		{"curseforge match", app.SearchHit{CurseForgeID: "cf1"}, model.TypeMod, true},
		{"other type", app.SearchHit{ModrinthID: "mr-rp"}, model.TypeMod, false},
		{"same type different project", app.SearchHit{ModrinthID: "mr-x"}, model.TypeMod, false},
		{"no ids", app.SearchHit{Slug: "sodium"}, model.TypeMod, false},
	} {
		if got := installedInPack(c.hit, entries, c.typ); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestRateLimitHelpers(t *testing.T) {
	if !isRateLimited(&model.Error{Code: model.CodeRateLimited, Message: "slow down"}) {
		t.Error("model rate limit not detected")
	}
	if !isRateLimited(&httpx.StatusError{Status: 429, Host: "api.modrinth.com"}) {
		t.Error("429 not detected")
	}
	if isRateLimited(&model.Error{Code: model.CodeNetwork, Message: "nope"}) {
		t.Error("non-rate-limit detected")
	}
	if isRateLimited(nil) {
		t.Error("nil detected")
	}

	p := searchProblem(&model.Error{Code: model.CodeRateLimited, Message: "CurseForge refuses more requests for now", Hint: "Wait a little, then retry"})
	if p.Message != "CurseForge refuses more requests for now" || p.Hint != "Wait a little, then retry" {
		t.Errorf("model rate limit problem = %+v", p)
	}
	p = searchProblem(&httpx.StatusError{Status: 429, Host: "api.modrinth.com"})
	if p.Message != "Rate limited by the mod source." || p.Hint != "Wait a moment, then try again." {
		t.Errorf("raw 429 problem = %+v", p)
	}
	p = searchProblem(&model.Error{Code: model.CodeNetwork, Message: "boom"})
	if p.Message != "boom" {
		t.Errorf("non-rate-limit problem = %+v", p)
	}
}
