package view

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"

	"github.com/rigerc/packdex/desktop/internal/engine"
	"github.com/rigerc/packdex/desktop/internal/library"
)

func writePackToml(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "packdex.toml"), []byte("format = 1\n"), 0o600); err != nil {
		t.Fatal(err)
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
	ui.TakeTurn(t)
	root := t.TempDir()
	packDir := filepath.Join(root, "mypack")
	writePackToml(t, packDir)
	store := filepath.Join(root, "library.json")
	if err := library.Save(store, library.File{Version: 1, Roots: []string{packDir}}); err != nil {
		t.Fatal(err)
	}

	eng := engine.NewFake()
	eng.SetOverview(packDir, app.OverviewResult{
		Dir:           packDir,
		Name:          "My Pack",
		Version:       "1.0.0",
		Minecraft:     "1.21.1",
		Loader:        model.Loader{Name: "neoforge", Version: "21.1.1"},
		Mods:          2,
		ResourcePacks: 1,
		Shaders:       0,
		HasLock:       true,
		Stale:         false,
	})
	eng.SetList(packDir, app.ListResult{Entries: []app.ListEntry{
		{Key: "sodium", Type: model.TypeMod, Name: "Sodium", Version: "0.6.0", Side: model.SideClient, Source: model.Modrinth, Locked: true},
		{Key: "lithium", Type: model.TypeMod, Name: "Lithium", Version: "0.14.0", Side: model.SideBoth, Source: model.Modrinth, Locked: true, Dependency: true},
	}}, nil)
	eng.SetWhy(packDir, "sodium", app.WhyResult{Key: "sodium", Requested: true, Paths: [][]string{}}, nil)
	eng.SetWhy(packDir, "lithium", app.WhyResult{Key: "lithium", Requested: false, Paths: [][]string{{"sodium", "lithium"}}}, nil)

	m := library.NewModel(eng, store)
	m.SetWatchDisabled(true)
	m.RefreshAllSync()
	m.LoadList(packDir, true)

	v := New(m, eng, nil)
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

	waitForText(t, tt, "Content")
	waitForText(t, tt, "Sodium")

	// Select an entry to see details.
	if err := tt.Click("Sodium"); err != nil {
		t.Fatalf("click entry: %v", err)
	}
	tt.Frame()
	waitForText(t, tt, "Requested directly in the manifest.")
}

func TestViewRefreshShowsHandEdit(t *testing.T) {
	ui.TakeTurn(t)
	root := t.TempDir()
	packDir := filepath.Join(root, "mypack")
	writePackToml(t, packDir)
	store := filepath.Join(root, "library.json")
	if err := library.Save(store, library.File{Version: 1, Roots: []string{packDir}}); err != nil {
		t.Fatal(err)
	}

	eng := engine.NewFake()
	eng.SetOverview(packDir, app.OverviewResult{
		Dir: packDir, Name: "My Pack", Minecraft: "1.21.1", Loader: model.Loader{Name: "neoforge", Version: "21.1.1"}, Mods: 1, HasLock: true,
	})
	eng.SetList(packDir, app.ListResult{Entries: []app.ListEntry{
		{Key: "sodium", Type: model.TypeMod, Name: "Sodium", Version: "0.6.0", Source: model.Modrinth, Locked: true},
	}}, nil)
	eng.SetWhy(packDir, "sodium", app.WhyResult{Key: "sodium", Requested: true}, nil)

	m := library.NewModel(eng, store)
	m.SetWatchDisabled(true)
	m.RefreshAllSync()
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
	ui.TakeTurn(t)
	root := t.TempDir()
	store := filepath.Join(root, "library.json")
	var roots []string
	eng := engine.NewFake()

	for i := 0; i < 10; i++ {
		dir := filepath.Join(root, fmt.Sprintf("pack-%02d", i))
		writePackToml(t, dir)
		roots = append(roots, dir)
		eng.SetOverview(dir, app.OverviewResult{
			Dir: dir, Name: fmt.Sprintf("Pack %02d", i), Minecraft: "1.21.1",
			Loader: model.Loader{Name: "neoforge", Version: "21.1.1"}, Mods: 200, HasLock: true,
		})
		entries := make([]app.ListEntry, 0, 200)
		for j := 0; j < 200; j++ {
			key := fmt.Sprintf("mod-%03d", j)
			entries = append(entries, app.ListEntry{Key: key, Type: model.TypeMod, Name: fmt.Sprintf("Mod %03d", j), Version: "1.0.0", Source: model.Modrinth, Locked: true})
			eng.SetWhy(dir, key, app.WhyResult{Key: key, Requested: true}, nil)
		}
		eng.SetList(dir, app.ListResult{Entries: entries}, nil)
	}

	if err := library.Save(store, library.File{Version: 1, Roots: roots}); err != nil {
		t.Fatal(err)
	}
	m := library.NewModel(eng, store)
	m.SetWatchDisabled(true)
	// Loads are structured as async in the real app; here we use Sync to make the
	// test deterministic, while still exercising the same fake-engine render path.
	m.RefreshAllSync()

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
