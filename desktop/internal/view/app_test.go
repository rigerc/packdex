package view

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"

	"github.com/rigerc/packdex/desktop/internal/fixture"
)

// libraryOf is a library with the packs, in a folder of its own.
func libraryOf(t *testing.T, packs ...fixture.Pack) *fixture.App {
	t.Helper()
	ui.TakeTurn(t)
	a, err := fixture.New(t.TempDir(), packs...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	return a
}

// myPack is a pack named "My Pack" with the entries.
func myPack(entries ...app.ListEntry) fixture.Pack {
	return fixture.Pack{Folder: "mypack", Entries: entries, Overview: app.OverviewResult{
		Name: "My Pack", Version: "1.0.0", Minecraft: "1.21.1",
		Loader: model.Loader{Name: "neoforge", Version: "21.1.1"}, Mods: len(entries), HasLock: true,
	}}
}

func TestPollGameStatusStopsOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		(&App{}).PollGameStatus(ctx, nil)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("game-status poller did not stop after cancellation")
	}
}

func waitForText(t *testing.T, tt *ui.Tester, want string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if tt.HasText(want) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	tt.Frame()
	if !tt.HasText(want) {
		t.Fatalf("missing text %q; got %v", want, tt.Texts())
	}
}

func TestViewRendersPacksAndOpensContent(t *testing.T) {
	a := libraryOf(t, myPack(
		app.ListEntry{Key: "sodium", Type: model.TypeMod, Name: "Sodium", Version: "0.6.0", Side: model.SideClient, Source: model.Modrinth, Locked: true},
		app.ListEntry{Key: "lithium", Type: model.TypeMod, Name: "Lithium", Version: "0.14.0", Side: model.SideBoth, Source: model.Modrinth, Locked: true, Dependency: true},
	))

	v := New(a.Library, a.Engine, nil)
	v.PickFolder = func() (string, error) { return "", nil }

	tt := ui.NewTester(func() { v.View() }, 1100, 720)
	tt.Frame()

	if !tt.HasText("All packs") {
		t.Fatalf("missing All packs; got %v", tt.Texts())
	}
	if !tt.HasText("My Pack") {
		t.Fatalf("missing pack name; got %v", tt.Texts())
	}
	if !tt.HasText("1.21.1") {
		t.Fatalf("missing minecraft version; got %v", tt.Texts())
	}

	// Select the pack by clicking its name in the table.
	if err := tt.Click("My Pack"); err != nil {
		t.Fatalf("click pack: %v", err)
	}
	tt.Frame()

	waitForText(t, tt, "About this pack")
	waitForText(t, tt, "Sodium")

	// Select an entry to see details.
	if err := tt.Click("Sodium"); err != nil {
		t.Fatalf("click entry: %v", err)
	}
	tt.Frame()
	waitForText(t, tt, "You added this")
}

func TestViewRefreshShowsHandEdit(t *testing.T) {
	a := libraryOf(t, myPack(
		app.ListEntry{Key: "sodium", Type: model.TypeMod, Name: "Sodium", Version: "0.6.0", Source: model.Modrinth, Locked: true},
	))
	eng, m, packDir := a.Engine, a.Library, a.Dirs[0]
	m.LoadList(packDir, true)

	v := New(m, eng, nil)
	tt := ui.NewTester(func() { v.View() }, 1100, 720)
	tt.Frame()
	waitForText(t, tt, "My Pack")

	// Simulate a hand edit: update engine and refresh.
	eng.SetOverview(packDir, app.OverviewResult{
		Dir: packDir, Name: "My Pack", Minecraft: "1.21.1", Loader: model.Loader{Name: "neoforge", Version: "21.1.1"}, Mods: 2, HasLock: true,
	})
	eng.SetList(packDir, app.ListResult{Entries: []app.ListEntry{
		{Key: "sodium", Type: model.TypeMod, Name: "Sodium", Version: "0.6.0", Source: model.Modrinth, Locked: true},
		{Key: "lithium", Type: model.TypeMod, Name: "Lithium", Version: "0.14.0", Source: model.Modrinth, Locked: true},
	}}, nil)
	eng.SetWhy(packDir, "lithium", app.WhyResult{Key: "lithium", Requested: true}, nil)

	m.RefreshAllSync()
	m.InvalidateList(packDir)
	m.LoadList(packDir, true)
	tt.Frame()
	// The all-packs table should show updated mod count eventually.
	waitForText(t, tt, "My Pack")

	// Open the pack and verify new entry is visible.
	if err := tt.Click("My Pack"); err != nil {
		t.Fatalf("click pack: %v", err)
	}
	tt.Frame()
	waitForText(t, tt, "Sodium")
	waitForText(t, tt, "Lithium")
}

func TestViewRendersManyPacksFastPath(t *testing.T) {
	packs := make([]fixture.Pack, 10)
	for i := range packs {
		entries := make([]app.ListEntry, 200)
		for j := range entries {
			entries[j] = app.ListEntry{Key: fmt.Sprintf("mod-%03d", j), Type: model.TypeMod, Name: fmt.Sprintf("Mod %03d", j), Version: "1.0.0", Source: model.Modrinth, Locked: true}
		}
		packs[i] = myPack(entries...)
		packs[i].Folder, packs[i].Overview.Name = fmt.Sprintf("pack-%02d", i), fmt.Sprintf("Pack %02d", i)
	}
	a := libraryOf(t, packs...)
	m, eng := a.Library, a.Engine

	v := New(m, eng, nil)
	tt := ui.NewTester(func() { v.View() }, 1100, 720)
	tt.Frame()

	if !tt.HasText("Pack 00") {
		texts := tt.Texts()
		if len(texts) > 10 {
			texts = texts[:10]
		}
		t.Fatalf("missing first pack; got %v", texts)
	}
	if !tt.HasText("10 packs") {
		t.Fatalf("missing count; got %v", tt.Texts())
	}
}
