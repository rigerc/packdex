package library

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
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
