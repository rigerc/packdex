// Package fixture makes named states of the app on a fake engine: for the tests
// of the view, and for cmd/packdex-harness, where an agent drives the same states
// by hand. Nothing in it uses the network or a pack of the user.
package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"

	"github.com/rigerc/packdex/desktop/internal/engine"
	"github.com/rigerc/packdex/desktop/internal/library"
	"github.com/rigerc/packdex/desktop/internal/tasks"
)

const (
	// slowAnswer is how long a platform takes in the state "slow": long enough to
	// look at what shows meanwhile.
	slowAnswer = 3 * time.Second
	// closeWait is how long Close waits for tasks to end.
	closeWait = 5 * time.Second

	parallelTasks = 3
)

// Pack is one pack of the library.
type Pack struct {
	// Dir is the folder of the pack. New makes it, and fills it in from Folder.
	Dir string
	// Folder names the folder when Dir is empty.
	Folder   string
	Overview app.OverviewResult
	Entries  []app.ListEntry
	// Err is why the pack cannot be read.
	Err error
	// Game is what is known of its last game.
	Game *app.GameStatusResult
}

// count sets the numbers of the overview from the entries.
func (p *Pack) count() {
	ov := &p.Overview
	ov.Mods, ov.ResourcePacks, ov.Shaders = 0, 0, 0
	for _, e := range p.Entries {
		switch e.Type {
		case model.TypeMod:
			ov.Mods++
		case model.TypeResourcePack:
			ov.ResourcePacks++
		case model.TypeShader:
			ov.Shaders++
		}
	}
}

// App is what the view needs, in a known state.
type App struct {
	Engine  *engine.Fake
	Library *library.Model
	Tasks   *tasks.Manager
	// Dirs are the folders of the packs, in order.
	Dirs []string
	// Screen is what the state is about: "all", "activity", "game", or a folder
	// of Dirs.
	Screen string

	begin func(*App)
}

// Begin starts the tasks of the state. The view must be there, to hear of them.
func (a *App) Begin() {
	if a.begin != nil {
		a.begin(a)
	}
}

// Close cancels the tasks that run.
func (a *App) Close() { a.Tasks.Shutdown(closeWait) }

// New makes the packs under root, and a library that has read them. The engine
// answers from the packs, and does nothing more until the caller sets its Fns.
func New(root string, packs ...Pack) (*App, error) {
	a, _, err := build(root, packs)
	return a, err
}

func build(root string, packs []Pack) (*App, *world, error) {
	var dirs []string
	for i := range packs {
		p := &packs[i]
		if p.Dir == "" {
			p.Dir = filepath.Join(root, p.Folder)
		}
		p.Overview.Dir = p.Dir
		if err := os.MkdirAll(p.Dir, 0o750); err != nil {
			return nil, nil, err
		}
		if err := os.WriteFile(filepath.Join(p.Dir, "packdex.toml"), []byte("format = 1\n"), 0o600); err != nil {
			return nil, nil, err
		}
		dirs = append(dirs, p.Dir)
	}
	e := engine.NewFake()
	w := newWorld(e, packs)
	e.SetConfig("player_name", app.ConfigEntry{Key: "player_name", Value: "Tester"})
	store := filepath.Join(root, "library.json")
	if err := library.Save(store, library.File{Version: library.Version, Roots: dirs}); err != nil {
		return nil, nil, err
	}
	m := library.NewModel(e, store)
	m.SetWatchDisabled(true)
	m.RefreshAllSync()
	return &App{Engine: e, Library: m, Tasks: tasks.NewManager(parallelTasks), Dirs: dirs, Screen: "all", begin: nil}, w, nil
}

// State is a named state of the app.
type State struct {
	Name  string
	About string

	packs func(root string) []Pack
	// screen is the screen the state is about, when it is not "all".
	screen func(*App) string
	setup  func(*world)
	begin  func(*App)
}

// States are the states there are, in the order to look at them.
func States() []State {
	first := func(a *App) string { return a.Dirs[0] }
	return []State{
		{Name: "empty", About: "no folder was added yet", packs: func(string) []Pack { return nil }},
		{Name: "library", About: "six packs: current, stale and missing locks, a long name, a linked launcher, and one that cannot be read", packs: libraryPacks},
		{Name: "pack", About: "one pack with mods, a dependency, a pin, and updates to find", packs: libraryPacks, screen: first},
		{Name: "broken-pack", About: "a pack whose manifest cannot be read", packs: libraryPacks, screen: func(a *App) string { return a.Dirs[len(a.Dirs)-1] }},
		{Name: "busy", About: "a pack that is being updated, another that waits, and a download", packs: libraryPacks, screen: first, begin: beginBusy},
		{Name: "failed-task", About: "a change that failed, with its reasons", packs: libraryPacks, screen: first, begin: beginFailed},
		{Name: "crashed-game", About: "a game that crashed, with its log", packs: crashedPacks, screen: first},
		{Name: "running-game", About: "a game that runs", packs: libraryPacks, screen: first, setup: startFirst},
		{Name: "slow", About: "the platforms take three seconds to answer", packs: libraryPacks, screen: first, setup: func(w *world) { w.delay = slowAnswer }},
		{Name: "offline", About: "the platforms cannot be reached", packs: libraryPacks, screen: first, setup: func(w *world) {
			w.fail = &model.Error{Code: model.CodeNetwork, Message: "modrinth cannot be reached", Hint: "Check the connection and try again."}
		}},
	}
}

// startFirst has the game of the first pack run.
func startFirst(w *world) {
	for dir := range w.packs {
		if strings.HasSuffix(dir, "frontier") {
			w.running[dir] = true
		}
	}
}

// Open makes the state with that name under root, which should be empty.
func Open(root, name string) (*App, error) {
	states := States()
	i := slices.IndexFunc(states, func(s State) bool { return s.Name == name })
	if i < 0 {
		names := make([]string, 0, len(states))
		for _, s := range states {
			names = append(names, s.Name)
		}
		return nil, fmt.Errorf("no state %q; there are %s", name, strings.Join(names, ", "))
	}
	s := states[i]
	a, w, err := build(root, s.packs(root))
	if err != nil {
		return nil, err
	}
	if s.setup != nil {
		s.setup(w)
	}
	w.wire()
	a.begin = s.begin
	if s.screen != nil {
		a.Screen = s.screen(a)
	}
	return a, nil
}

func overview(name string) app.OverviewResult {
	return app.OverviewResult{
		Name: name, Version: "1.4.0", Summary: "Exploration and tech", Minecraft: "1.21.1",
		Loader: model.Loader{Name: "neoforge", Version: "21.1.219"}, HasLock: true,
	}
}

func libraryPacks(string) []Pack {
	packs := []Pack{
		{Folder: "frontier", Overview: overview("Cobblestone Frontier"), Entries: startingEntries()},
		{Folder: "skyward", Overview: overview("Skyward Reborn"), Entries: startingEntries()},
		{Folder: "vanilla-plus", Overview: overview("Vanilla Plus Lite"), Entries: startingEntries()[:2]},
		{Folder: "long", Overview: overview("The Extraordinarily Long Name of a Modpack About Exploration"), Entries: startingEntries()},
		{Folder: "blank", Overview: overview("Blank Slate")},
		{Folder: "broken", Err: &model.Error{
			Code: model.CodeManifestInvalid, Message: `packdex.toml: line 4: unknown field "modz"`, Hint: "Fix the file and try again.",
		}},
	}
	for i := range packs {
		packs[i].count()
	}
	packs[0].Overview.Launcher = &app.OverviewLauncher{Name: "prism", Instance: "Frontier"}
	packs[1].Overview.Stale = true
	packs[2].Overview.HasLock = false
	return packs
}

// crashedPacks is the library after the game of its first pack crashed.
func crashedPacks(root string) []Pack {
	packs := libraryPacks(root)
	code := 1
	log := filepath.Join(root, "latest.log")
	var text strings.Builder
	for i := range 200 {
		fmt.Fprintf(&text, "[12:%02d:%02d] [Render thread/INFO] [minecraft/Minecraft]: Loading part %d of the game\n", i/60, i%60, i)
	}
	if err := os.WriteFile(log, []byte(text.String()), 0o600); err != nil {
		log = "" // the state then shows no log
	}
	ended := time.Date(2027, 1, 1, 12, 3, 20, 0, time.UTC)
	packs[0].Game = &app.GameStatusResult{
		Dir: filepath.Join(root, packs[0].Folder, "run", "client"), Log: log,
		Last:        &app.GameEnd{Started: ended.Add(-time.Minute), Ended: ended, ExitCode: &code, Stopped: false, Failed: true},
		CrashReport: filepath.Join(root, packs[0].Folder, "run", "client", "crash-reports", "crash-2027-01-01_12.03.20-client.txt"),
		Reasons:     []string{"Create needs Flywheel 1.0 or later"},
	}
	return packs
}

// untilCancelled reports events and then goes on until the task is cancelled.
func untilCancelled(events ...app.Event) tasks.Func {
	return func(ctx context.Context, task *tasks.Task) (tasks.Result, error) {
		for _, e := range events {
			task.RecordEvent(e)
		}
		<-ctx.Done()
		return tasks.Result{}, ctx.Err()
	}
}

func beginBusy(a *App) {
	const mb = 1_000_000
	a.Tasks.Submit(tasks.KindUpdate, a.Dirs[0], "Cobblestone Frontier", untilCancelled(
		app.Event{Message: "Fetching 96 files"},
		app.Event{Done: 41, Total: 96, Bytes: 52 * mb, TotalBytes: 120 * mb},
	))
	// The same pack, so it waits.
	a.Tasks.Submit(tasks.KindRemove, a.Dirs[0], "Cobblestone Frontier", untilCancelled())
	a.Tasks.Submit(tasks.KindPrepare, a.Dirs[1], "Skyward Reborn", untilCancelled(
		app.Event{Message: "Getting Minecraft 1.21.1"},
		app.Event{Done: 900, Total: 3_600, Bytes: 80 * mb, TotalBytes: 410 * mb},
	))
}

func beginFailed(a *App) {
	a.Tasks.Submit(tasks.KindRemove, a.Dirs[0], "Cobblestone Frontier", func(context.Context, *tasks.Task) (tasks.Result, error) {
		return tasks.Result{}, &model.Error{
			Code: model.CodeConflict, Message: "packdex.lock changed on disk", Hint: "Read the pack again, and try once more.",
			Entries: []string{"waystones", "supplementaries"}, Err: errors.New("another program wrote it"),
		}
	})
}
