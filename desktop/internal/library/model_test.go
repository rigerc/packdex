package library

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"

	"github.com/rigerc/packdex/desktop/internal/engine"
)

// slowEngine reads packs only once gate is closed.
type slowEngine struct {
	*engine.Fake
	gate chan struct{}
}

func (s slowEngine) Overview(dir string) (app.OverviewResult, error) {
	<-s.gate
	return s.Fake.Overview(dir)
}

func makePack(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "packdex.toml"), []byte("format = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func newStore(t *testing.T, roots ...string) string {
	t.Helper()
	store := filepath.Join(t.TempDir(), "library.json")
	if err := Save(store, File{Version: Version, Roots: roots}); err != nil {
		t.Fatal(err)
	}
	return store
}

func TestAddRootWhileLoadingKeepsTheOthers(t *testing.T) {
	ui.TakeTurn(t)
	dir := t.TempDir()
	a, b, c := makePack(t, filepath.Join(dir, "a")), makePack(t, filepath.Join(dir, "b")), makePack(t, filepath.Join(dir, "c"))
	store := newStore(t, a, b)
	gate := make(chan struct{})
	defer close(gate)
	m := NewModel(slowEngine{engine.NewFake(), gate}, store)
	m.SetWatchDisabled(true)
	m.Start(func(func()) {}) // nothing is shown yet
	if err := m.AddRoot(c); err != nil {
		t.Fatal(err)
	}
	if f, err := Load(store); err != nil || !slices.Equal(f.Roots, []string{a, b, c}) {
		t.Errorf("roots %q, %v", f.Roots, err)
	}
	if err := m.RemoveRoot(a); err != nil {
		t.Fatal(err)
	}
	if f, err := Load(store); err != nil || !slices.Equal(f.Roots, []string{b, c}) {
		t.Errorf("roots %q, %v", f.Roots, err)
	}
}

func TestLibraryThatCannotBeReadStays(t *testing.T) {
	ui.TakeTurn(t)
	pack := makePack(t, t.TempDir())
	store := filepath.Join(t.TempDir(), "library.json")
	for _, text := range []string{`{"version":2,"roots":["/a","/b"]}`, `{"version":1,"roots":[`} {
		if err := os.WriteFile(store, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		m := NewModel(engine.NewFake(), store)
		m.SetWatchDisabled(true)
		if m.AddRoot(pack) == nil || m.RemoveRoot("/a") == nil {
			t.Error("no error")
		}
		if got, err := os.ReadFile(store); err != nil || string(got) != text { //nolint:gosec // the test's own file
			t.Errorf("file %q, %v", got, err)
		}
	}
}

func TestRefreshDropsRememberedLists(t *testing.T) {
	ui.TakeTurn(t)
	pack := makePack(t, t.TempDir())
	fake := engine.NewFake()
	m := NewModel(fake, newStore(t, pack))
	m.SetWatchDisabled(true)
	keys := func() string {
		var out []string
		for _, e := range m.LoadList(pack, false).List.Entries {
			out = append(out, e.Key)
		}
		return strings.Join(out, " ")
	}
	one, two := app.ListEntry{Key: "one"}, app.ListEntry{Key: "two"}
	fake.SetList(pack, app.ListResult{Entries: []app.ListEntry{one}}, nil)
	m.RefreshAllSync()
	if got := keys(); got != "one" {
		t.Fatal(got)
	}
	fake.SetList(pack, app.ListResult{Entries: []app.ListEntry{one, two}}, nil)
	m.RefreshAllSync()
	if got := keys(); got != "one two" {
		t.Errorf("after a refresh: %q", got)
	}
}

// listDuringRefresh refreshes the pack while its list is being read.
type listDuringRefresh struct {
	*engine.Fake
	refresh func()
}

func (e *listDuringRefresh) List(q app.ListRequest) (app.ListResult, []model.Warning, error) {
	res, warnings, err := e.Fake.List(q)
	if refresh := e.refresh; refresh != nil {
		e.refresh = nil
		refresh()
	}
	return res, warnings, err
}

func TestListReadBeforeAChangeIsNotRemembered(t *testing.T) {
	ui.TakeTurn(t)
	pack := makePack(t, t.TempDir())
	e := &listDuringRefresh{Fake: engine.NewFake()}
	m := NewModel(e, newStore(t, pack))
	m.SetWatchDisabled(true)
	m.RefreshAllSync()
	e.refresh = func() {
		e.SetList(pack, app.ListResult{Entries: []app.ListEntry{{Key: "new"}}}, nil)
		m.RefreshPackSync(pack)
	}
	m.LoadList(pack, false)
	if got := m.LoadList(pack, false).List.Entries; len(got) != 1 {
		t.Errorf("the old list was remembered: %+v", got)
	}
}

// A refresh that another one overtook shows nothing, so "loading" cannot stay.
func TestOvertakenRefreshShowsNothing(t *testing.T) {
	ui.TakeTurn(t)
	pack := makePack(t, t.TempDir())
	gate := make(chan struct{})
	m := NewModel(slowEngine{engine.NewFake(), gate}, newStore(t, pack))
	m.SetWatchDisabled(true)
	posts := make(chan func(), 16)
	m.Start(func(fn func()) { posts <- fn })
	first := <-posts // of the first refresh: loading
	close(gate)
	m.RefreshAllSync()
	deadline := time.After(5 * time.Second)
	for shown := false; !shown; {
		select {
		case fn := <-posts:
			fn()
			shown = len(m.Packs.Peek()) == 1
		case <-deadline:
			t.Fatal("the packs are not shown")
		}
	}
	first()
	if m.Loading.Peek() {
		t.Error("still loading")
	}
}

type eventWatcher struct {
	mu      sync.Mutex
	starts  int
	stops   int
	dirs    []string
	onEvent func(WatchEvent)
}

func (w *eventWatcher) Start(dirs []string, onEvent func(WatchEvent)) WatchStatus {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.starts++
	w.dirs = append([]string(nil), dirs...)
	w.onEvent = onEvent
	return WatchStatus{Watching: len(dirs)}
}

func (w *eventWatcher) Stop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.stops++
	w.onEvent = nil
}

func (w *eventWatcher) emit(dir string) {
	w.mu.Lock()
	onEvent := w.onEvent
	w.mu.Unlock()
	if onEvent != nil {
		onEvent(WatchEvent{Dir: dir})
	}
}

func (w *eventWatcher) snapshot() (int, int, []string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.starts, w.stops, append([]string(nil), w.dirs...)
}

type channelOverviewEngine struct {
	*engine.Fake
	calls chan string
}

func (e *channelOverviewEngine) Overview(dir string) (app.OverviewResult, error) {
	result, err := e.Fake.Overview(dir)
	e.calls <- dir
	return result, err
}

func nextPost(t *testing.T, posts <-chan func()) func() {
	t.Helper()
	select {
	case fn := <-posts:
		return fn
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for a posted library update")
		return nil
	}
}

func waitForLibrary(t *testing.T, m *Model, ready func([]PackInfo) bool) {
	t.Helper()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	timeout := time.NewTimer(5 * time.Second)
	defer timeout.Stop()
	for {
		packs := m.PacksSnapshot()
		if ready(packs) {
			return
		}
		select {
		case <-ticker.C:
		case <-timeout.C:
			t.Fatalf("library did not reach expected state: %+v", packs)
		}
	}
}

func TestWatchEventsRefreshPacksAndRescanRoots(t *testing.T) {
	ui.TakeTurn(t)
	root := t.TempDir()
	packA := makePack(t, filepath.Join(root, "a"))
	fake := engine.NewFake()
	fake.SetOverview(packA, app.OverviewResult{Dir: packA, Name: "A"})
	fake.SetList(packA, app.ListResult{Entries: []app.ListEntry{{Key: "old"}}}, nil)
	eng := &channelOverviewEngine{Fake: fake, calls: make(chan string, 16)}
	m := NewModel(eng, newStore(t, root))
	posts := make(chan func(), 16)
	m.SetPost(func(fn func()) { posts <- fn })
	watcher := &eventWatcher{}
	m.watcher = watcher
	m.RefreshAllSync()
	nextPost(t, posts)()
	nextPost(t, posts)()
	if got := <-eng.calls; got != packA {
		t.Fatalf("initial overview dir = %q, want %q", got, packA)
	}
	starts, _, dirs := watcher.snapshot()
	if starts != 1 || !slices.Contains(dirs, root) || !slices.Contains(dirs, packA) {
		t.Fatalf("watch start = %d, dirs %q", starts, dirs)
	}
	if got := m.LoadList(packA, false).List.Entries; len(got) != 1 || got[0].Key != "old" {
		t.Fatalf("initial list = %+v", got)
	}

	fake.SetOverview(packA, app.OverviewResult{Dir: packA, Name: "edited"})
	fake.SetList(packA, app.ListResult{Entries: []app.ListEntry{{Key: "new"}}}, nil)
	watcher.emit(packA)
	nextPost(t, posts)()
	if got := <-eng.calls; got != packA {
		t.Fatalf("pack event overview dir = %q, want %q", got, packA)
	}
	nextPost(t, posts)()
	waitForLibrary(t, m, func(packs []PackInfo) bool {
		return len(packs) == 1 && packs[0].Overview.Name == "edited"
	})
	if got := m.LoadList(packA, false).List.Entries; len(got) != 1 || got[0].Key != "new" {
		t.Fatalf("list after pack event = %+v", got)
	}

	packB := makePack(t, filepath.Join(root, "b"))
	fake.SetOverview(packB, app.OverviewResult{Dir: packB, Name: "new pack"})
	watcher.emit(root)
	nextPost(t, posts)()
	nextPost(t, posts)()
	seenA, seenB := false, false
	for !seenA || !seenB {
		select {
		case dir := <-eng.calls:
			seenA = seenA || dir == packA
			seenB = seenB || dir == packB
		case <-time.After(5 * time.Second):
			t.Fatal("root event did not reload all discovered packs")
		}
	}
	nextPost(t, posts)()
	waitForLibrary(t, m, func(packs []PackInfo) bool {
		return len(packs) == 2 && slices.ContainsFunc(packs, func(p PackInfo) bool { return p.Dir == packB && p.Loaded })
	})
	watcher.emit(filepath.Join(root, "removed"))
	nextPost(t, posts)()
	nextPost(t, posts)()
	seenA, seenB = false, false
	for !seenA || !seenB {
		select {
		case dir := <-eng.calls:
			seenA = seenA || dir == packA
			seenB = seenB || dir == packB
		case <-time.After(5 * time.Second):
			t.Fatal("unknown watch event did not rescan the library")
		}
	}
	nextPost(t, posts)()
	m.Stop()
	watcher.emit(root)
	starts, stops, _ := watcher.snapshot()
	if starts != 3 || stops != 1 {
		t.Errorf("watcher lifecycle starts=%d stops=%d, want 3 and 1", starts, stops)
	}
}

func TestStopPreventsAnInFlightRefreshFromStartingWatchers(t *testing.T) {
	ui.TakeTurn(t)
	root := t.TempDir()
	makePack(t, filepath.Join(root, "a"))
	m := NewModel(engine.NewFake(), newStore(t, root))
	watcher := &eventWatcher{}
	m.watcher = watcher
	entered := make(chan func())
	release := make(chan struct{})
	m.SetPost(func(fn func()) {
		entered <- fn
		<-release
		fn()
	})
	refreshed := make(chan struct{})
	go func() {
		m.RefreshAllSync()
		close(refreshed)
	}()
	<-entered
	m.Stop()
	close(release)
	select {
	case <-refreshed:
	case <-time.After(5 * time.Second):
		t.Fatal("refresh did not finish after Stop")
	}
	starts, _, _ := watcher.snapshot()
	if starts != 0 {
		t.Fatalf("Stop was followed by %d watcher starts", starts)
	}
	if len(m.Roots.Peek()) != 0 || len(m.Packs.Peek()) != 0 {
		t.Fatalf("stopped refresh published UI state: roots=%q packs=%+v", m.Roots.Peek(), m.Packs.Peek())
	}
}

type orderedOverviewEngine struct {
	*engine.Fake
	mu           sync.Mutex
	calls        int
	firstStarted chan struct{}
	releaseFirst chan struct{}
	finished     chan string
}

func (e *orderedOverviewEngine) Overview(dir string) (app.OverviewResult, error) {
	e.mu.Lock()
	e.calls++
	call := e.calls
	e.mu.Unlock()
	name := "new"
	if call == 1 {
		name = "old"
		close(e.firstStarted)
		<-e.releaseFirst
	}
	e.finished <- name
	return app.OverviewResult{Dir: dir, Name: name}, nil
}

func TestRefreshPackDiscardsAnOvertakenOverview(t *testing.T) {
	ui.TakeTurn(t)
	pack := makePack(t, t.TempDir())
	m := NewModel(engine.NewFake(), newStore(t, pack))
	m.SetWatchDisabled(true)
	m.RefreshAllSync()
	eng := &orderedOverviewEngine{
		Fake: engine.NewFake(), firstStarted: make(chan struct{}),
		releaseFirst: make(chan struct{}), finished: make(chan string, 2),
	}
	m.engine = eng
	m.RefreshPack(pack)
	<-eng.firstStarted
	m.RefreshPackSync(pack)
	if name := <-eng.finished; name != "new" {
		t.Fatalf("second overview = %q, want new", name)
	}
	close(eng.releaseFirst)
	if name := <-eng.finished; name != "old" {
		t.Fatalf("first overview = %q, want old", name)
	}
	if got := m.PacksSnapshot(); len(got) != 1 || got[0].Overview.Name != "new" {
		t.Fatalf("late overview overwrote the new one: %+v", got)
	}
}
