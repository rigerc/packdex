package view

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/httpx"
	"github.com/rigerc/packdex/internal/model"

	"github.com/rigerc/packdex/desktop/internal/engine"
	"github.com/rigerc/packdex/desktop/internal/tasks"
)

// authoringFixture is a window on one pack with two entries and a fake engine.
type authoringFixture struct {
	t    *testing.T
	dir  string
	eng  *engine.Fake
	mgr  *tasks.Manager
	view *App
	tt   *ui.Tester
}

func newAuthoringFixture(t *testing.T) *authoringFixture {
	t.Helper()
	pack := myPack(
		app.ListEntry{Key: "sodium", Type: model.TypeMod, Name: "Sodium", Version: "0.6.0", Side: model.SideClient, Source: model.Modrinth, Locked: true},
		app.ListEntry{Key: "lithium", Type: model.TypeMod, Name: "Lithium", Version: "0.14.0", Source: model.Modrinth, Locked: true, Pin: "0.14.0"},
		app.ListEntry{Key: "balm", Type: model.TypeMod, Name: "Balm", Version: "1.0", Source: model.Modrinth, Locked: true, Dependency: true},
	)
	pack.Overview.Summary = "A pack"
	a := libraryOf(t, pack)
	v := New(a.Library, a.Engine, a.Tasks)
	tt := ui.NewTester(func() { v.View() }, 1100, 720)
	tt.Frame()
	f := &authoringFixture{t: t, dir: a.Dirs[0], eng: a.Engine, mgr: a.Tasks, view: v, tt: tt}
	waitForText(t, tt, "My Pack")
	if err := tt.Click("My Pack"); err != nil {
		t.Fatalf("open the pack: %v", err)
	}
	waitForText(t, tt, "Sodium")
	return f
}

func (f *authoringFixture) click(label string) {
	f.t.Helper()
	f.tt.Frame()
	if err := f.tt.Click(label); err != nil {
		f.t.Fatalf("click %q: %v\nshown: %v", label, err, f.tt.Texts())
	}
	f.tt.Frame()
}

// press clicks the control with a name, and not the text that labels it.
func (f *authoringFixture) press(role ui.AccessRole, name string) {
	f.t.Helper()
	f.tt.Frame()
	at, ok := f.tt.AccessByRole(role, name)
	if !ok {
		f.t.Fatalf("no %q to press; shown: %v", name, f.tt.Texts())
	}
	f.tt.ClickAt(middle(at.Bounds))
	f.tt.Frame()
}

// choose opens the menu of a button, and chooses an item of it.
func (f *authoringFixture) choose(menu, item string) {
	f.t.Helper()
	f.click(menu)
	if err := f.tt.ChooseMenuItem(item); err != nil {
		f.t.Fatalf("%v; menu %q", err, f.tt.Menu())
	}
	f.tt.Frame()
}

// finished waits for the newest task to end and returns it.
func (f *authoringFixture) finished() tasks.View {
	f.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		f.tt.Frame()
		if snaps := f.mgr.Snapshots(); len(snaps) > 0 && snaps[0].Status.IsTerminal() {
			if f.view.TaskRev != nil {
				f.view.TaskRev.Update(func(v int) int { return v + 1 })
			}
			f.tt.Frame()
			return snaps[0]
		}
		time.Sleep(5 * time.Millisecond)
	}
	f.t.Fatalf("no task ended: %+v", f.mgr.Snapshots())
	return tasks.View{}
}

func (f *authoringFixture) wantCalls(name string, n int) []string {
	f.t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		f.tt.Frame()
		if got := f.eng.CallsOf(name); len(got) >= n {
			return got
		}
		time.Sleep(5 * time.Millisecond)
	}
	f.t.Fatalf("calls of %s = %v, want %d", name, f.eng.CallsOf(name), n)
	return nil
}

func TestAddModsSearchesPreviewsAndAdds(t *testing.T) {
	f := newAuthoringFixture(t)
	f.eng.SearchFn = func(_ context.Context, _ string, _ app.SearchOptions) (app.SearchResult, error) {
		return app.SearchResult{Hits: []app.SearchHit{
			{Name: "Jade", Slug: "jade", Summary: "Shows what you look at", From: []string{"moddex"}, ModrinthID: "AAAAAAAA", Downloads: 1_500_000,
				Rating: &app.Rating{Score: 4.5, Count: 3, URL: "https://moddex.gg/jade/reviews", Attribution: app.ReviewsAttribution}},
			{Name: "Jei", Slug: "jei", Summary: "Items", From: []string{"modrinth"}, ModrinthID: "BBBBBBBB"},
		}}, nil
	}
	f.eng.AddFn = func(_ context.Context, _ string, o app.AddOptions) (app.AddResult, []model.Warning, error) {
		return app.AddResult{DryRun: o.DryRun, Changes: []app.Change{
			{Key: "jade", Name: "Jade", Action: app.ActionAdded, To: "8.0"},
			{Key: "balm", Name: "Balm", Action: app.ActionAdded, To: "1.0", Dependency: true, NeededBy: []string{"jade"}},
		}}, nil, nil
	}

	f.click("Add…")
	waitForText(t, f.tt, "Add to My Pack")
	waitForText(t, f.tt, "Jade")
	waitForText(t, f.tt, "1.5M downloads")
	waitForText(t, f.tt, "Reviews from ModDex")
	waitForText(t, f.tt, "Choose projects to see what adding them changes")
	if got := f.eng.CallsOf("Search"); len(got) == 0 {
		t.Fatalf("the dialog did not search on opening")
	}

	f.click("Jade")
	waitForText(t, f.tt, "What this adds")
	waitForText(t, f.tt, "8.0")
	waitForText(t, f.tt, "needed by jade")
	calls := f.wantCalls("Add", 1)
	if calls[0] != "Add "+f.dir+" mr:AAAAAAAA dry=true" {
		t.Errorf("preview call = %q", calls[0])
	}
	if got := f.eng.CallsOf("Add"); len(got) != 1 {
		t.Fatalf("nothing is added before the button: %v", got)
	}

	f.click("Add 1")
	task := f.finished()
	if task.Kind != tasks.KindAdd || task.Status != tasks.StatusSucceeded || task.Result.Summary != "2 added; installed" {
		t.Fatalf("task = %+v", task)
	}
	calls = f.wantCalls("Add", 2)
	if calls[1] != "Add "+f.dir+" mr:AAAAAAAA dry=false" {
		t.Errorf("add call = %q", calls[1])
	}
	waitForText(t, f.tt, "Add: 2 added")
}

func TestAddModsShowsAPreviewThatFails(t *testing.T) {
	f := newAuthoringFixture(t)
	f.eng.SearchFn = func(context.Context, string, app.SearchOptions) (app.SearchResult, error) {
		return app.SearchResult{Hits: []app.SearchHit{{Name: "Jade", Slug: "jade", ModrinthID: "AAAAAAAA"}}}, nil
	}
	f.eng.AddFn = func(context.Context, string, app.AddOptions) (app.AddResult, []model.Warning, error) {
		return app.AddResult{}, nil, &model.Error{Code: model.CodeNoVersion, Message: "jade has no file for Minecraft 1.21.1", Hint: "Try another version"}
	}
	f.click("Add…")
	waitForText(t, f.tt, "Jade")
	f.click("Jade")
	waitForText(t, f.tt, "jade has no file for Minecraft 1.21.1")
	waitForText(t, f.tt, "Try another version")
	// The button does nothing while the preview is an error.
	f.click("Add 1")
	time.Sleep(50 * time.Millisecond)
	if got := f.eng.CallsOf("Add"); len(got) != 1 || len(f.mgr.Snapshots()) != 0 {
		t.Errorf("calls = %v, tasks = %+v", got, f.mgr.Snapshots())
	}
}

func TestAddModsMoreResultsAsksForTheNextPage(t *testing.T) {
	f := newAuthoringFixture(t)
	full := make([]app.SearchHit, searchPageSize)
	for i := range full {
		id := string(rune('A'+i/10)) + string(rune('a'+i%10))
		full[i] = app.SearchHit{Name: "Mod " + id, Slug: "mod-" + id, ModrinthID: "ID" + id}
	}
	f.eng.SearchFn = func(_ context.Context, _ string, o app.SearchOptions) (app.SearchResult, error) {
		if o.Offset == 0 {
			return app.SearchResult{Hits: full}, nil
		}
		return app.SearchResult{Hits: []app.SearchHit{{Name: "Last one", Slug: "last", ModrinthID: "IDlast"}}}, nil
	}
	f.click("Add…")
	waitForText(t, f.tt, "More results")
	f.click("More results")
	calls := f.wantCalls("Search", 2)
	if calls[1] != `Search `+f.dir+` "" type=mod offset=20` {
		t.Errorf("second search = %q", calls[1])
	}
	// The short page that answers it is the last one.
	deadline := time.Now().Add(2 * time.Second)
	for f.tt.HasText("More results") && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
		f.tt.Frame()
	}
	if f.tt.HasText("More results") {
		t.Error("More results stays after a short page")
	}
}

func TestAddModsDedupesSamePageAndMoreResults(t *testing.T) {
	f := newAuthoringFixture(t)
	// Raw page is full (so More results shows) but contains duplicates that merge down.
	page0 := []app.SearchHit{
		{Name: "Sodium SR", Slug: "sodium", Type: model.TypeMod, ModrinthID: "mr-sodium", From: []string{"modrinth"}, Downloads: 100},
		{Name: "Sodium SR", Slug: "sodium", Type: model.TypeMod, CurseForgeID: "cf-sodium", From: []string{"curseforge"}, Downloads: 200},
		{Name: "Phosphor", Slug: "phosphor", Type: model.TypeMod, ModrinthID: "mr-phosphor", From: []string{"modrinth"}},
	}
	for len(page0) < searchPageSize {
		page0 = append(page0, app.SearchHit{Name: "Phosphor", Slug: "phosphor", Type: model.TypeMod, ModrinthID: "mr-phosphor", From: []string{"modrinth"}})
	}
	f.eng.SearchFn = func(_ context.Context, _ string, o app.SearchOptions) (app.SearchResult, error) {
		if o.Offset == 0 {
			return app.SearchResult{Hits: page0}, nil
		}
		return app.SearchResult{Hits: []app.SearchHit{
			{Name: "Sodium SR", Slug: "sodium", Type: model.TypeMod, ModrinthID: "mr-sodium", From: []string{"modrinth"}},
			{Name: "Lithium SR", Slug: "lithium", Type: model.TypeMod, ModrinthID: "mr-lithium", From: []string{"modrinth"}},
		}}, nil
	}
	f.click("Add…")
	waitForText(t, f.tt, "Sodium SR")
	waitForText(t, f.tt, "Modrinth, CurseForge")
	sodiums := 0
	for _, txt := range f.tt.Texts() {
		if txt == "Sodium SR" {
			sodiums++
		}
	}
	if sodiums != 2 {
		t.Fatalf("Sodium SR shown %d times on first page, want 2 (one row); texts=%v", sodiums, f.tt.Texts())
	}

	f.click("More results")
	f.wantCalls("Search", 2)
	waitForText(t, f.tt, "Lithium SR")
	sodiums = 0
	for _, txt := range f.tt.Texts() {
		if txt == "Sodium SR" {
			sodiums++
		}
	}
	if sodiums != 2 {
		t.Fatalf("Sodium SR shown %d times after more results, want 2 (one row); texts=%v", sodiums, f.tt.Texts())
	}
}

func TestAddModsMarksInstalledAndDoesNotAdd(t *testing.T) {
	pack := myPack(
		app.ListEntry{Key: "sodium", Type: model.TypeMod, Name: "Sodium", Version: "0.6.0", Source: model.Modrinth, Locked: true, ModrinthID: "mr-sodium", CurseForgeID: "cf-sodium"},
	)
	a := libraryOf(t, pack)
	v := New(a.Library, a.Engine, a.Tasks)
	tt := ui.NewTester(func() { v.View() }, 1100, 720)
	tt.Frame()
	f := &authoringFixture{t: t, dir: a.Dirs[0], eng: a.Engine, mgr: a.Tasks, view: v, tt: tt}
	waitForText(t, tt, "My Pack")
	if err := tt.Click("My Pack"); err != nil {
		t.Fatalf("open the pack: %v", err)
	}
	waitForText(t, tt, "Sodium")

	f.eng.SearchFn = func(context.Context, string, app.SearchOptions) (app.SearchResult, error) {
		return app.SearchResult{Hits: []app.SearchHit{
			{Name: "Sodium from search", Slug: "sodium", Type: model.TypeMod, ModrinthID: "mr-sodium", From: []string{"modrinth"}},
			{Name: "Iris", Slug: "iris", Type: model.TypeMod, ModrinthID: "mr-iris", From: []string{"modrinth"}},
		}}, nil
	}
	f.eng.AddFn = func(_ context.Context, _ string, o app.AddOptions) (app.AddResult, []model.Warning, error) {
		return app.AddResult{DryRun: o.DryRun, Changes: []app.Change{{Key: "iris", Name: "Iris", Action: app.ActionAdded, To: "1.0"}}}, nil, nil
	}

	f.click("Add…")
	waitForText(t, f.tt, "Already in pack")
	waitForText(t, f.tt, "Sodium from search")
	waitForText(t, f.tt, "Iris")

	f.click("Sodium from search")
	time.Sleep(50 * time.Millisecond)
	f.tt.Frame()
	if !f.tt.HasText("Choose projects to see what adding them changes") {
		t.Fatalf("installed hit should not be previewed; texts=%v", f.tt.Texts())
	}
	if got := f.eng.CallsOf("Add"); len(got) != 0 {
		t.Fatalf("installed hit triggered add preview: %v", got)
	}

	f.click("Iris")
	waitForText(t, f.tt, "What this adds")
	f.wantCalls("Add", 1)
	f.click("Add 1")
	task := f.finished()
	if task.Kind != tasks.KindAdd || task.Status != tasks.StatusSucceeded {
		t.Fatalf("task = %+v", task)
	}
	calls := f.eng.CallsOf("Add")
	if calls[len(calls)-1] != "Add "+f.dir+" mr:mr-iris dry=false" {
		t.Fatalf("add calls = %v", calls)
	}
}

func TestAddModsRateLimitShowsMessageAndRetry(t *testing.T) {
	f := newAuthoringFixture(t)
	f.eng.SearchFn = func(_ context.Context, _ string, _ app.SearchOptions) (app.SearchResult, error) {
		if len(f.eng.CallsOf("Search")) == 1 {
			return app.SearchResult{}, &httpx.StatusError{Status: 429, Host: "api.modrinth.com"}
		}
		return app.SearchResult{Hits: []app.SearchHit{{Name: "Sodium", Slug: "sodium", ModrinthID: "mr-sodium", From: []string{"modrinth"}}}}, nil
	}
	f.click("Add…")
	waitForText(t, f.tt, "Rate limited by the mod source.")
	waitForText(t, f.tt, "Wait a moment, then try again.")
	waitForText(t, f.tt, "Try again")
	// Retry is guarded during the cooldown.
	f.click("Try again")
	time.Sleep(50 * time.Millisecond)
	f.tt.Frame()
	if got := len(f.eng.CallsOf("Search")); got != 1 {
		t.Fatalf("retry spammed during cooldown: %d calls", got)
	}
	time.Sleep(searchRateLimitCooldown + 50*time.Millisecond)
	f.click("Try again")
	f.wantCalls("Search", 2)
	waitForText(t, f.tt, "Sodium")
}

func TestAddModsRateLimitOnMoreResultsKeepsHits(t *testing.T) {
	f := newAuthoringFixture(t)
	// Full raw page so More results shows, but only a few unique items remain.
	full := []app.SearchHit{
		{Name: "Mod Aa", Slug: "mod-aa", ModrinthID: "IDaa", From: []string{"modrinth"}},
		{Name: "Mod Ab", Slug: "mod-ab", ModrinthID: "IDab", From: []string{"modrinth"}},
	}
	for len(full) < searchPageSize {
		full = append(full, app.SearchHit{Name: "Mod Aa", Slug: "mod-aa", ModrinthID: "IDaa", From: []string{"modrinth"}})
	}
	f.eng.SearchFn = func(_ context.Context, _ string, o app.SearchOptions) (app.SearchResult, error) {
		if o.Offset == 0 {
			return app.SearchResult{Hits: full}, nil
		}
		if len(f.eng.CallsOf("Search")) == 2 {
			return app.SearchResult{}, &model.Error{Code: model.CodeRateLimited, Message: "CurseForge refuses more requests for now", Hint: "Wait a little, then retry"}
		}
		return app.SearchResult{Hits: []app.SearchHit{{Name: "Last one", Slug: "last", ModrinthID: "IDlast", From: []string{"modrinth"}}}}, nil
	}
	f.click("Add…")
	waitForText(t, f.tt, "Mod Aa")
	waitForText(t, f.tt, "More results")
	f.click("More results")
	waitForText(t, f.tt, "CurseForge refuses more requests for now")
	// Existing hits are still visible.
	waitForText(t, f.tt, "Mod Aa")
	waitForText(t, f.tt, "Try again")

	time.Sleep(searchRateLimitCooldown + 50*time.Millisecond)
	f.click("Try again")
	f.wantCalls("Search", 3)
	waitForText(t, f.tt, "Last one")
	waitForText(t, f.tt, "Mod Aa")
}

func TestAddModsShowsPartialSourceWarning(t *testing.T) {
	f := newAuthoringFixture(t)
	f.eng.SearchFn = func(_ context.Context, _ string, _ app.SearchOptions) (app.SearchResult, error) {
		return app.SearchResult{
			Hits:     []app.SearchHit{{Name: "Sodium", Slug: "sodium", ModrinthID: "mr-sodium", From: []string{"modrinth"}}},
			Warnings: []model.Warning{{Code: model.CodePlatform, Message: "search on curseforge failed: rate limited"}},
		}, nil
	}
	f.click("Add…")
	waitForText(t, f.tt, "Sodium")
	waitForText(t, f.tt, "search on curseforge failed: rate limited")
}

func TestUpdateShowsTheChangesBeforeMakingThem(t *testing.T) {
	f := newAuthoringFixture(t)
	f.eng.UpdateFn = func(_ context.Context, _ string, _ []string, check, _ bool) (app.UpdateResult, []model.Warning, error) {
		return app.UpdateResult{Check: check,
			Changes: []app.Change{{Key: "sodium", Name: "Sodium", Action: app.ActionUpdated, From: "0.6.0", To: "0.6.1"}},
			Skipped: []app.Skipped{{Key: "lithium", Reason: "pinned to 0.14.0"}},
		}, nil, nil
	}
	f.click("Update all…")
	waitForText(t, f.tt, "0.6.0 → 0.6.1")
	waitForText(t, f.tt, "Lithium stays: pinned to 0.14.0")
	calls := f.wantCalls("Update", 1)
	if calls[0] != "Update "+f.dir+"  check=true force=false" {
		t.Errorf("check call = %q", calls[0])
	}
	f.click("Update 1")
	task := f.finished()
	if task.Kind != tasks.KindUpdate || task.Status != tasks.StatusSucceeded || task.Result.Summary != "1 updated; installed" {
		t.Fatalf("task = %+v", task)
	}
	calls = f.wantCalls("Update", 2)
	if calls[1] != "Update "+f.dir+"  check=false force=false" {
		t.Errorf("update call = %q", calls[1])
	}
}

func TestUpdateOfOneEntryAndNothingToDo(t *testing.T) {
	f := newAuthoringFixture(t)
	f.click("Sodium")
	waitForText(t, f.tt, "All details")
	f.click("Update…")
	// The entry's Update… opens the dialog for that entry alone.
	waitForText(t, f.tt, "Everything is up to date.")
	calls := f.wantCalls("Update", 1)
	if calls[0] != "Update "+f.dir+" sodium check=true force=false" {
		t.Errorf("check call = %q", calls[0])
	}
	f.press(ui.RoleButton, "Update")
	time.Sleep(50 * time.Millisecond)
	if len(f.mgr.Snapshots()) != 0 {
		t.Errorf("a task ran with nothing to update: %+v", f.mgr.Snapshots())
	}
}

func TestEntryActionsPinUnpinPairAndRemove(t *testing.T) {
	f := newAuthoringFixture(t)
	f.eng.PinFn = func(_ context.Context, _, key, _ string, _ bool) (app.PinResult, []model.Warning, error) {
		return app.PinResult{Key: key, Pin: "0.6.0", Version: "0.6.0"}, nil, nil
	}
	f.eng.RemoveFn = func(context.Context, string, []string) (app.RemoveResult, []model.Warning, error) {
		return app.RemoveResult{Changes: []app.Change{{Key: "sodium", Action: app.ActionRemoved, From: "0.6.0"}}}, nil, nil
	}

	f.click("Sodium")
	waitForText(t, f.tt, "All details")
	f.choose("More for this entry", "Pin to this version")
	if task := f.finished(); task.Status != tasks.StatusSucceeded || task.Result.Summary != "sodium is held at 0.6.0; installed" {
		t.Fatalf("pin task = %+v", task)
	}
	f.wantCalls("Pin", 1)
	if got := f.eng.CallsOf("Pin")[0]; got != "Pin "+f.dir+" sodium version= remove=false" {
		t.Errorf("pin call = %q", got)
	}

	f.choose("More for this entry", "Pair with the other platform")
	f.finished()
	if got := f.wantCalls("Pair", 1)[0]; got != "Pair "+f.dir+" sodium " {
		t.Errorf("pair call = %q", got)
	}

	f.choose("More for this entry", "Remove…")
	waitForText(t, f.tt, "Remove Sodium?")
	if got := f.eng.CallsOf("Remove"); len(got) != 0 {
		t.Fatalf("removed before the confirmation: %v", got)
	}
	f.click("Remove")
	task := f.finished()
	if task.Kind != tasks.KindRemove || task.Result.Summary != "1 removed; installed" {
		t.Fatalf("remove task = %+v", task)
	}
	if got := f.wantCalls("Remove", 1)[0]; got != "Remove "+f.dir+" sodium" {
		t.Errorf("remove call = %q", got)
	}
}

func TestPinnedEntryOffersUnpin(t *testing.T) {
	f := newAuthoringFixture(t)
	f.click("Lithium")
	waitForText(t, f.tt, "Pinned to")
	f.choose("More for this entry", "Unpin")
	f.finished()
	if got := f.wantCalls("Pin", 1)[0]; got != "Pin "+f.dir+" lithium version= remove=true" {
		t.Errorf("unpin call = %q", got)
	}
}

func TestDependencyHasNoRemoveOrEdit(t *testing.T) {
	f := newAuthoringFixture(t)
	f.click("Balm")
	waitForText(t, f.tt, "Only a dependency")
	f.click("More for this entry")
	if menu := f.tt.Menu(); len(menu) == 0 || slices.Contains(menu, "Remove…") || slices.Contains(menu, "Edit…") || f.tt.HasText("Edit…") {
		t.Errorf("a dependency can be removed or edited: %q, %q", menu, f.tt.Texts())
	}
}

func TestEditEntrySavesWhatChanged(t *testing.T) {
	f := newAuthoringFixture(t)
	f.click("Sodium")
	f.click("Edit…")
	waitForText(t, f.tt, "Settings of Sodium")
	f.click("Optional: players can switch it off")
	f.click("Save")
	if task := f.finished(); task.Kind != tasks.KindEdit || task.Status != tasks.StatusSucceeded {
		t.Fatalf("task = %+v", task)
	}
	if got := f.wantCalls("EditEntry", 1)[0]; got != "EditEntry "+f.dir+" sodium optional=true" {
		t.Errorf("edit call = %q", got)
	}
}

func TestEditEntryWithNothingChangedDoesNothing(t *testing.T) {
	f := newAuthoringFixture(t)
	f.click("Sodium")
	f.click("Edit…")
	waitForText(t, f.tt, "Settings of Sodium")
	f.click("Save")
	time.Sleep(50 * time.Millisecond)
	if len(f.mgr.Snapshots()) != 0 || len(f.eng.CallsOf("EditEntry")) != 0 {
		t.Errorf("tasks = %+v, calls = %v", f.mgr.Snapshots(), f.eng.Calls)
	}
}

func TestPackSettingsSaveTheChangedFields(t *testing.T) {
	f := newAuthoringFixture(t)
	f.eng.EditPackFn = func(app.EditPackRequest) (app.EditPackResult, error) { return app.EditPackResult{Changed: true}, nil }
	f.choose("More", "Pack settings…")
	waitForText(t, f.tt, "Pack settings")
	f.press(ui.RoleTextField, "Name")
	f.tt.Key(0, ui.KeyEnd)
	f.tt.Type(" Two")
	f.tt.Frame()
	f.click("Save")
	if task := f.finished(); task.Kind != tasks.KindEdit || task.Status != tasks.StatusSucceeded || task.Result.Summary != "pack settings saved" {
		t.Fatalf("task = %+v", task)
	}
	if got := f.wantCalls("EditPack", 1)[0]; got != "EditPack "+f.dir+" name=My Pack Two" {
		t.Errorf("edit call = %q", got)
	}
}

func TestPackSettingsRefuseAnEmptyName(t *testing.T) {
	f := newAuthoringFixture(t)
	f.choose("More", "Pack settings…")
	waitForText(t, f.tt, "Pack settings")
	f.press(ui.RoleTextField, "Version")
	f.tt.Key(0, ui.KeyEnd)
	for range "1.0.0" {
		f.tt.Key(0, ui.KeyBackspace)
	}
	f.tt.Frame()
	f.click("Save")
	waitForText(t, f.tt, "The version takes 1 to 64 characters.")
	if len(f.eng.CallsOf("EditPack")) != 0 {
		t.Error("saved an empty version")
	}
}

func TestNewVersionsAreCheckedBeforeTheyAreApplied(t *testing.T) {
	f := newAuthoringFixture(t)
	f.eng.MinecraftFn = func(context.Context) ([]string, error) { return []string{"1.21.4", "1.21.1"}, nil }
	f.eng.LoaderFn = func(_ context.Context, _, mc string) ([]string, error) {
		if mc == "1.21.4" {
			return []string{"21.4.9"}, nil
		}
		return []string{"21.1.2", "21.1.1"}, nil
	}
	f.eng.UpdateVersionsFn = func(_ context.Context, q app.VersionsRequest) (app.VersionsResult, []model.Warning, error) {
		return app.VersionsResult{
			Check: q.Check, LoaderName: "neoforge",
			Minecraft: app.VersionChange{From: "1.21.1", To: "1.21.1"}, Loader: app.VersionChange{From: "21.1.1", To: "21.1.2"},
			Changes: []app.Change{{Key: "sodium", Name: "Sodium", Action: app.ActionUpdated, From: "0.6.0", To: "0.6.1"}},
		}, nil, nil
	}
	f.choose("More", "New versions…")
	waitForText(t, f.tt, "New versions for My Pack")
	waitForText(t, f.tt, "Now Minecraft 1.21.1 with NeoForge 21.1.1")

	// Nothing was asked yet, so there is nothing to apply.
	f.click("Apply")
	time.Sleep(30 * time.Millisecond)
	if len(f.mgr.Snapshots()) != 0 {
		t.Fatal("applied without a check")
	}
	f.click("Check what this does")
	waitForText(t, f.tt, "NeoForge 21.1.1 → 21.1.2")
	waitForText(t, f.tt, "0.6.0 → 0.6.1")
	calls := f.wantCalls("UpdateVersions", 1)
	if calls[0] != "UpdateVersions "+f.dir+" mc= loader=21.1.1 check=true drop=false" {
		t.Errorf("check call = %q", calls[0])
	}
}

func TestFailedChangeShowsItsErrorAndHint(t *testing.T) {
	f := newAuthoringFixture(t)
	f.eng.RemoveFn = func(context.Context, string, []string) (app.RemoveResult, []model.Warning, error) {
		return app.RemoveResult{}, nil, &model.Error{Code: model.CodeConflict, Message: "sodium is needed", Hint: "Remove what needs it", Entries: []string{"iris"}}
	}
	f.click("Sodium")
	f.choose("More for this entry", "Remove…")
	waitForText(t, f.tt, "Remove Sodium?")
	f.click("Remove")
	if task := f.finished(); task.Status != tasks.StatusFailed {
		t.Fatalf("task = %+v", task)
	}
	waitForText(t, f.tt, "Remove failed: sodium is needed")
	waitForText(t, f.tt, "Remove what needs it")
	waitForText(t, f.tt, "iris")
	f.click("Dismiss")
	f.tt.Frame()
	if f.tt.HasText("Remove failed") {
		t.Error("the line stays after Dismiss")
	}
}

func TestNewVersionsApplyAfterAChosenMinecraft(t *testing.T) {
	f := newAuthoringFixture(t)
	f.eng.MinecraftFn = func(context.Context) ([]string, error) { return []string{"1.21.4", "1.21.1"}, nil }
	f.eng.LoaderFn = func(context.Context, string, string) ([]string, error) { return []string{"21.4.9"}, nil }
	f.eng.UpdateVersionsFn = func(_ context.Context, q app.VersionsRequest) (app.VersionsResult, []model.Warning, error) {
		return app.VersionsResult{
			Check: q.Check, LoaderName: "neoforge",
			Minecraft: app.VersionChange{From: "1.21.1", To: "1.21.4"}, Loader: app.VersionChange{From: "21.1.1", To: "21.4.9"},
			Changes: []app.Change{{Key: "sodium", Action: app.ActionUpdated, From: "0.6.0", To: "0.6.5"}},
		}, nil, nil
	}
	f.choose("More", "New versions…")
	waitForText(t, f.tt, "Now Minecraft 1.21.1")
	f.press(ui.RolePopUpButton, "Minecraft")
	f.click("1.21.4")
	f.click("Check what this does")
	waitForText(t, f.tt, "Minecraft 1.21.1 → 1.21.4")
	f.click("Apply")
	task := f.finished()
	if task.Kind != tasks.KindVersions || task.Status != tasks.StatusSucceeded || task.Result.Summary != "1 updated; installed" {
		t.Fatalf("task = %+v", task)
	}
	calls := f.eng.CallsOf("UpdateVersions")
	if len(calls) != 2 || calls[0] != "UpdateVersions "+f.dir+" mc=1.21.4 loader=latest check=true drop=false" || calls[1] != "UpdateVersions "+f.dir+" mc=1.21.4 loader=latest check=false drop=false" {
		t.Errorf("calls = %q", calls)
	}
}

func TestNewVersionsThatBlockCannotBeApplied(t *testing.T) {
	f := newAuthoringFixture(t)
	f.eng.MinecraftFn = func(context.Context) ([]string, error) { return []string{"1.21.4", "1.21.1"}, nil }
	f.eng.UpdateVersionsFn = func(_ context.Context, q app.VersionsRequest) (app.VersionsResult, []model.Warning, error) {
		return app.VersionsResult{
			Check: q.Check, LoaderName: "neoforge",
			Minecraft: app.VersionChange{From: "1.21.1", To: "1.21.4"}, Loader: app.VersionChange{From: "21.1.1", To: "21.4.9"},
			Blocked: []app.Blocked{{Key: "sodium", Kind: app.BlockedMissing, Reason: "no file for 1.21.4"}},
		}, nil, &model.Error{Code: model.CodeNoVersion, Message: "1 entry has no file for the new versions", Hint: "Drop it, or stay", Entries: []string{"sodium"}}
	}
	f.choose("More", "New versions…")
	waitForText(t, f.tt, "Now Minecraft 1.21.1")
	f.press(ui.RolePopUpButton, "Minecraft")
	f.click("1.21.4")
	f.click("Check what this does")
	waitForText(t, f.tt, "In the way: Sodium (missing): no file for 1.21.4")
	waitForText(t, f.tt, "1 entry has no file for the new versions")
	f.click("Apply")
	time.Sleep(30 * time.Millisecond)
	if len(f.mgr.Snapshots()) != 0 {
		t.Errorf("applied with entries in the way: %+v", f.mgr.Snapshots())
	}
}

// A dialog has to show its buttons in the smallest window.
func TestDialogsFitTheSmallestWindow(t *testing.T) {
	const width, height = 860, 560
	for _, c := range []struct {
		name, open, button string
		prepare            func(f *authoringFixture)
	}{
		{"add", "Add…", "Add 1", func(f *authoringFixture) {
			f.eng.SearchFn = func(context.Context, string, app.SearchOptions) (app.SearchResult, error) {
				hits := make([]app.SearchHit, 20)
				for i := range hits {
					hits[i] = app.SearchHit{Name: "Mod " + string(rune('A'+i)), Slug: "mod", ModrinthID: "ID" + string(rune('A'+i)), Summary: "A summary", From: []string{"modrinth"}}
				}
				return app.SearchResult{Hits: hits}, nil
			}
			f.eng.AddFn = func(context.Context, string, app.AddOptions) (app.AddResult, []model.Warning, error) {
				changes := make([]app.Change, 8)
				for i := range changes {
					changes[i] = app.Change{Key: "k" + string(rune('a'+i)), Action: app.ActionAdded, To: "1"}
				}
				return app.AddResult{Changes: changes}, nil, nil
			}
		}},
		{"update", "Update all…", "Update 8", func(f *authoringFixture) {
			f.eng.UpdateFn = func(context.Context, string, []string, bool, bool) (app.UpdateResult, []model.Warning, error) {
				changes := make([]app.Change, 8)
				for i := range changes {
					changes[i] = app.Change{Key: "k" + string(rune('a'+i)), Action: app.ActionUpdated, From: "1", To: "2"}
				}
				return app.UpdateResult{Changes: changes}, nil, nil
			}
		}},
		{"versions", "New versions…", "Apply", nil},
		{"settings", "Pack settings…", "Save", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newAuthoringFixture(t)
			if c.prepare != nil {
				c.prepare(f)
			}
			f.tt.Resize(width, height)
			f.tt.Frame()
			if c.prepare != nil {
				f.click(c.open)
			} else {
				f.choose("More", c.open)
			}
			if c.name == "add" {
				waitForText(t, f.tt, "Mod A")
				f.click("Mod A")
				waitForText(t, f.tt, "New")
			}
			if c.name == "update" {
				waitForText(t, f.tt, "Update 8")
			}
			f.tt.Frame()
			r, ok := f.tt.Find(c.button)
			if !ok {
				t.Fatalf("no %q button; shown %v", c.button, f.tt.Texts())
			}
			if r.Y < 0 || r.Y+r.H > height || r.X < 0 || r.X+r.W > width {
				t.Errorf("%q is at %+v, outside %dx%d", c.button, r, width, height)
			}
		})
	}
}

func TestVersionsDialogWithAResultFitsTheSmallestWindow(t *testing.T) {
	f := newAuthoringFixture(t)
	f.eng.MinecraftFn = func(context.Context) ([]string, error) { return []string{"1.21.4", "1.21.1"}, nil }
	f.eng.UpdateVersionsFn = func(_ context.Context, q app.VersionsRequest) (app.VersionsResult, []model.Warning, error) {
		changes := make([]app.Change, 10)
		for i := range changes {
			changes[i] = app.Change{Key: "k" + string(rune('a'+i)), Action: app.ActionUpdated, From: "1", To: "2"}
		}
		return app.VersionsResult{
			Check: q.Check, LoaderName: "neoforge", Changes: changes,
			Minecraft: app.VersionChange{From: "1.21.1", To: "1.21.4"}, Loader: app.VersionChange{From: "21.1.1", To: "21.4.9"},
			Blocked: []app.Blocked{{Key: "x", Kind: app.BlockedMissing, Reason: "no file"}, {Key: "y", Kind: app.BlockedMissing, Reason: "no file"}},
		}, nil, nil
	}
	f.tt.Resize(860, 560)
	f.tt.Frame()
	f.choose("More", "New versions…")
	waitForText(t, f.tt, "Now Minecraft 1.21.1")
	f.press(ui.RolePopUpButton, "Minecraft")
	f.click("1.21.4")
	f.click("Check what this does")
	waitForText(t, f.tt, "Minecraft 1.21.1 → 1.21.4")
	f.tt.Frame()
	r, ok := f.tt.Find("Apply")
	if !ok || r.Y+r.H > 560 {
		t.Errorf("Apply is at %+v (found %t)", r, ok)
	}
}

func TestBulkSelectionUpdateSelected(t *testing.T) {
	f := newAuthoringFixture(t)
	f.eng.UpdateFn = func(_ context.Context, _ string, keys []string, check, _ bool) (app.UpdateResult, []model.Warning, error) {
		changes := make([]app.Change, 0, len(keys))
		for _, k := range keys {
			changes = append(changes, app.Change{Key: k, Name: k, Action: app.ActionUpdated, From: "old", To: "new"})
		}
		return app.UpdateResult{Check: check, Changes: changes}, nil, nil
	}

	f.click("Sodium")
	waitForText(t, f.tt, "1 entry selected")
	f.click("Lithium")
	waitForText(t, f.tt, "2 entries selected")

	f.click("Update selected")
	waitForText(t, f.tt, "Update 2 entries")
	f.wantCalls("Update", 1)
	if got := f.eng.CallsOf("Update")[0]; got != "Update "+f.dir+" lithium,sodium check=true force=false" {
		t.Fatalf("check call = %q", got)
	}
	f.click("Update 2")
	task := f.finished()
	if task.Kind != tasks.KindUpdate || task.Status != tasks.StatusSucceeded || task.Result.Summary != "2 updated; installed" {
		t.Fatalf("task = %+v", task)
	}
}

func TestBulkSelectionRemoveSelectedSkipsDependencies(t *testing.T) {
	f := newAuthoringFixture(t)
	f.eng.RemoveFn = func(_ context.Context, _ string, keys []string) (app.RemoveResult, []model.Warning, error) {
		changes := make([]app.Change, 0, len(keys))
		for _, k := range keys {
			changes = append(changes, app.Change{Key: k, Action: app.ActionRemoved, From: "1.0"})
		}
		return app.RemoveResult{Changes: changes}, nil, nil
	}

	// Select an editable entry and a dependency.
	f.click("Sodium")
	waitForText(t, f.tt, "1 entry selected")
	f.click("Balm")
	waitForText(t, f.tt, "2 entries selected")

	f.click("Remove selected")
	waitForText(t, f.tt, "Remove Sodium?")
	waitForText(t, f.tt, "removes it from the game folder after confirmation")
	f.click("Remove")
	task := f.finished()
	if task.Kind != tasks.KindRemove || task.Status != tasks.StatusSucceeded || task.Result.Summary != "1 removed; installed" {
		t.Fatalf("task = %+v", task)
	}
	if got := f.wantCalls("Remove", 1)[0]; got != "Remove "+f.dir+" sodium" {
		t.Fatalf("remove call = %q", got)
	}
}

func TestBulkSelectionClearAndDependencyOnly(t *testing.T) {
	f := newAuthoringFixture(t)

	f.click("Balm")
	waitForText(t, f.tt, "1 entry selected")
	// Dependency-only selection cannot be removed.
	f.tt.Frame()
	// Remove selected should be disabled; clicking it should do nothing.
	if err := f.tt.Click("Remove selected"); err == nil {
		// If clickable, it should have been disabled; ensure no dialog opened.
		f.tt.Frame()
		if f.tt.HasText("Remove Balm?") {
			t.Fatal("dependency-only remove should not open dialog")
		}
	}
	if f.tt.HasText("Remove Balm?") {
		t.Fatal("remove dialog opened for dependency")
	}

	f.click("Clear selection")
	f.tt.Frame()
	if f.tt.HasText("1 entry selected") {
		t.Fatalf("selection was not cleared: %q", f.tt.Texts())
	}
}
func TestUpdateFailureStillRefreshesPack(t *testing.T) {
	f := newAuthoringFixture(t)
	refreshed := make(chan string, 4)
	f.view.refreshPackFn = func(dir string) { refreshed <- dir }
	// The change saved its files, then something else failed.
	f.eng.UpdateFn = func(_ context.Context, _ string, _ []string, check, _ bool) (app.UpdateResult, []model.Warning, error) {
		if check {
			return app.UpdateResult{Check: true, Changes: []app.Change{{Key: "sodium", Name: "Sodium", Action: app.ActionUpdated, From: "0.6.0", To: "0.6.1"}}}, nil, nil
		}
		f.eng.SetOverview(f.dir, app.OverviewResult{
			Dir: f.dir, Name: "Renamed Pack", Version: "1.0.0", Minecraft: "1.21.1",
			Loader: model.Loader{Name: "neoforge", Version: "21.1.1"}, Mods: 3, HasLock: true,
		})
		return app.UpdateResult{Changes: []app.Change{{Key: "sodium", Name: "Sodium", Action: app.ActionUpdated, From: "0.6.0", To: "0.6.1"}}}, nil, &model.Error{Code: model.CodeConflict, Message: "install failed"}
	}
	f.click("Update all…")
	waitForText(t, f.tt, "0.6.0 → 0.6.1")
	f.click("Update 1")
	task := f.finished()
	if task.Status != tasks.StatusFailed {
		t.Fatalf("task = %+v", task)
	}
	select {
	case dir := <-refreshed:
		if dir != f.dir {
			t.Fatalf("refreshed %q", dir)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("pack was not refreshed after a failed change")
	}
	// The saved files are what the library must read again.
	f.view.Library.RefreshPackSync(f.dir)
	f.tt.Frame()
	waitForText(t, f.tt, "Renamed Pack")
}

func TestPlayFailureStillRefreshesPack(t *testing.T) {
	pack := myPack(app.ListEntry{Key: "sodium", Type: model.TypeMod, Name: "Sodium", Version: "0.6.0", Source: model.Modrinth, Locked: true})
	a := libraryOf(t, pack)
	v := New(a.Library, a.Engine, a.Tasks)
	tt := ui.NewTester(func() { v.View() }, 1100, 720)
	tt.Frame()
	waitForText(t, tt, "My Pack")

	dir := a.Dirs[0]
	refreshed := make(chan string, 4)
	v.refreshPackFn = func(got string) { refreshed <- got }
	a.Engine.PlayFn = func(_ context.Context, _ app.PlayRequest) (app.PlayResult, []model.Warning, error) {
		// Play synced a stale lock before failing.
		a.Engine.SetOverview(dir, app.OverviewResult{
			Dir: dir, Name: "Renamed Pack", Version: "1.0.0", Minecraft: "1.21.1",
			Loader: model.Loader{Name: "neoforge", Version: "21.1.1"}, Mods: 1, HasLock: true,
		})
		return app.PlayResult{}, nil, &model.Error{Code: model.CodeConflict, Message: "install failed"}
	}

	l := newLaunch(v.Nav)
	v.submitPlayTask(l, dir, "My Pack", tasks.KindPlay, "", ownLauncher, "")

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		snaps := a.Tasks.Snapshots()
		if len(snaps) > 0 && snaps[0].Status.IsTerminal() {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	snaps := a.Tasks.Snapshots()
	if len(snaps) == 0 || snaps[0].Status != tasks.StatusFailed {
		t.Fatalf("task = %+v", snaps)
	}
	select {
	case got := <-refreshed:
		if got != dir {
			t.Fatalf("refreshed %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("pack was not refreshed after a failed play")
	}
	v.Library.RefreshPackSync(dir)
	tt.Frame()
	waitForText(t, tt, "Renamed Pack")
}

func TestUpdateInstallsAfterConfirmation(t *testing.T) {
	f := newAuthoringFixture(t)
	f.eng.UpdateFn = func(_ context.Context, _ string, _ []string, _, _ bool) (app.UpdateResult, []model.Warning, error) {
		return app.UpdateResult{Changes: []app.Change{{Action: app.ActionUpdated, Key: "sodium", From: "0.6.0", To: "0.6.1"}}}, nil, nil
	}
	installed := make(chan app.InstallRequest, 1)
	f.eng.InstallFn = func(_ context.Context, dir string, o app.InstallRequest) (app.InstallResult, []model.Warning, error) {
		if dir != f.dir {
			t.Fatalf("install dir=%q", dir)
		}
		installed <- o
		return app.InstallResult{Changed: true}, nil, nil
	}

	f.click("Update all…")
	waitForText(t, f.tt, "Update 1")
	f.click("Update 1")
	select {
	case req := <-installed:
		if req.Side != model.SideClient {
			t.Fatalf("install side=%q", req.Side)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("install was not called")
	}
	if got := f.eng.CallsOf("Install"); len(got) != 1 {
		t.Fatalf("install calls=%v all=%v", got, f.eng.Calls)
	}
}

func TestInstallFailureAfterSaveIsReported(t *testing.T) {
	f := newAuthoringFixture(t)
	f.eng.UpdateFn = func(_ context.Context, _ string, _ []string, _, _ bool) (app.UpdateResult, []model.Warning, error) {
		return app.UpdateResult{Changes: []app.Change{{Action: app.ActionUpdated, Key: "sodium", From: "0.6.0", To: "0.7.0"}}}, nil, nil
	}
	f.eng.InstallFn = func(context.Context, string, app.InstallRequest) (app.InstallResult, []model.Warning, error) {
		return app.InstallResult{}, nil, fmt.Errorf("disk full")
	}
	refreshed := make(chan struct{}, 4)
	f.view.refreshPackFn = func(string) { refreshed <- struct{}{} }

	f.click("Sodium")
	f.click("Update…")
	waitForText(t, f.tt, "Update Sodium")
	waitForText(t, f.tt, "Update 1")
	f.click("Update 1")
	select {
	case <-refreshed:
	case <-time.After(3 * time.Second):
		t.Fatalf("expected refresh after install failure; tasks=%+v", f.mgr.Snapshots())
	}
	task := f.finished()
	if task.Status != tasks.StatusFailed {
		t.Fatalf("task=%+v", task)
	}
	if !strings.Contains(task.Err, "pack files changed, but install failed") {
		t.Fatalf("err=%q", task.Err)
	}
}
