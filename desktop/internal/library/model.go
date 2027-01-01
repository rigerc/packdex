package library

import (
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"

	"github.com/rigerc/packdex/desktop/internal/engine"
)

// PackInfo is one discovered pack with its loaded overview.
type PackInfo struct {
	Dir      string
	Root     string
	Overview app.OverviewResult
	Err      error
	Loaded   bool
}

// DisplayName returns the pack name or its folder name.
func (p PackInfo) DisplayName() string {
	if p.Overview.Name != "" {
		return p.Overview.Name
	}
	return filepath.Base(p.Dir)
}

// PackListResult is cached list data for a pack.
type PackListResult struct {
	Dir      string
	List     app.ListResult
	Warnings []model.Warning
	Err      error
	Loaded   bool
}

// Model owns the desktop library state. Signals are updated on the main thread
// via Post.
type Model struct {
	engine engine.Engine
	store  string

	Roots    *ui.Signal[[]string]
	Packs    *ui.Signal[[]PackInfo]
	Loading  *ui.Signal[bool]
	Err      *ui.Signal[string] // top-level error message
	Revision *ui.Signal[int]
	Table    *ui.Signal[bool] // the packs show as a table, and not as cards

	mu            sync.Mutex
	roots         []string
	packs         []FoundPack
	byDir         map[string]PackInfo
	lists         map[string]PackListResult
	post          func(func())
	watcher       directoryWatcher
	started       bool
	stopped       bool
	gen           int
	packGen       map[string]uint64
	listGen       int // changes when remembered lists are dropped
	watchDisabled bool
	watchStatus   WatchStatus
	reconcileStop chan struct{}

	storeMu sync.Mutex // held while library.json is read and then changed
	watchMu sync.Mutex // held while the watcher is replaced
}

// NewModel creates a library model. storePath is the library.json path.
func NewModel(eng engine.Engine, storePath string) *Model {
	f, _ := Load(storePath) // the first refresh reports what is wrong with it
	return &Model{
		engine:   eng,
		store:    storePath,
		Roots:    ui.NewSignalFunc([]string{}, slices.Equal),
		Packs:    ui.NewSignalFunc([]PackInfo{}, nil),
		Loading:  ui.NewSignal(false),
		Err:      ui.NewSignal(""),
		Revision: ui.NewSignal(0),
		Table:    ui.NewSignal(f.Table),
		byDir:    map[string]PackInfo{},
		lists:    map[string]PackListResult{},
		packGen:  map[string]uint64{},
		watcher:  &Watcher{},
		post:     func(fn func()) { fn() },
	}
}

// SetPost sets the function used to marshal updates to the main thread.
func (m *Model) SetPost(post func(func())) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if post == nil {
		post = func(fn func()) { fn() }
	}
	m.post = post
}

// Start loads roots/packs and begins watching. It is safe to call once.
func (m *Model) Start(post func(func())) {
	m.SetPost(post)
	m.mu.Lock()
	if m.started {
		m.mu.Unlock()
		return
	}
	m.started = true
	m.reconcileStop = make(chan struct{})
	m.mu.Unlock()
	go m.reconcileLoop()
	m.RefreshAll()
}

func (m *Model) reconcileLoop() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			m.mu.Lock()
			stopped, disabled, status := m.stopped, m.watchDisabled, m.watchStatus
			m.mu.Unlock()
			if stopped {
				return
			}
			if !disabled && status.Watching == 0 && status.Failed > 0 {
				m.RefreshAll()
			}
		case <-m.reconcileStop:
			return
		}
	}
}

// Stop stops file watching.
func (m *Model) Stop() {
	m.watchMu.Lock()
	defer m.watchMu.Unlock()
	m.mu.Lock()
	m.stopped = true
	ch := m.reconcileStop
	m.reconcileStop = nil
	m.mu.Unlock()
	if ch != nil {
		close(ch)
	}
	m.watcher.Stop()
}

// AddRoot adds a root folder, persists it, and refreshes.
func (m *Model) AddRoot(root string) error {
	root = cleanAbs(root)
	if root == "" {
		return nil
	}
	return m.changeRoots(func(roots []string) []string {
		if slices.Contains(roots, root) {
			return roots
		}
		return append(roots, root)
	})
}

// ShowTable shows the packs as a table or as cards, and keeps that for the next
// start.
func (m *Model) ShowTable(table bool) error {
	m.Table.Set(table)
	m.storeMu.Lock()
	defer m.storeMu.Unlock()
	f, err := Load(m.store)
	if err != nil {
		return err
	}
	f.Table = table
	return Save(m.store, f)
}

// changeRoots changes the roots in library.json. They come from the file, not
// from memory: it may not be loaded yet, and one that cannot be read is an error
// here and stays as it is.
func (m *Model) changeRoots(change func([]string) []string) error {
	m.storeMu.Lock()
	defer m.storeMu.Unlock()
	f, err := Load(m.store)
	if err != nil {
		return err
	}
	f.Roots = change(f.Roots)
	if err := Save(m.store, f); err != nil {
		return err
	}
	m.RefreshAll()
	return nil
}

// RemoveRoot removes a root folder, persists it, and refreshes.
func (m *Model) RemoveRoot(root string) error {
	root = cleanAbs(root)
	return m.changeRoots(func(roots []string) []string {
		return slices.DeleteFunc(roots, func(r string) bool { return cleanAbs(r) == root })
	})
}

// RefreshAll reloads roots from disk, discovers packs, and loads overviews off
// the main thread.
func (m *Model) RefreshAll() {
	go m.refreshAll()
}

// RefreshAllSync reloads roots/packs synchronously. It is intended for tests.
func (m *Model) RefreshAllSync() {
	m.refreshAll()
}

func (m *Model) refreshAll() {
	m.mu.Lock()
	if m.stopped {
		m.mu.Unlock()
		return
	}
	m.gen++
	gen, send := m.gen, m.post
	m.mu.Unlock()
	// A refresh that a newer one overtook must not show its older state.
	post := func(fn func()) {
		send(func() {
			if m.isCurrent(gen) {
				fn()
			}
		})
	}

	f, err := Load(m.store)
	if err != nil {
		post(func() {
			m.Err.Set(err.Error())
			m.Loading.Set(false)
		})
		return
	}
	roots := append([]string{}, f.Roots...)
	found := Discover(roots)

	post(func() {
		m.Roots.Set(append([]string{}, roots...))
		m.Loading.Set(true)
		m.Err.Set("")
	})

	// Watched before anything is read, so that no change is missed in between.
	m.mu.Lock()
	if m.stopped || gen != m.gen {
		m.mu.Unlock()
		return
	}
	m.roots, m.packs = roots, found
	m.mu.Unlock()
	m.restartWatch(gen)

	infos := make([]PackInfo, len(found))
	for i, p := range found {
		ov, oerr := m.engine.Overview(p.Dir)
		infos[i] = PackInfo{Dir: p.Dir, Root: p.Root, Overview: ov, Err: oerr, Loaded: true}
	}

	m.mu.Lock()
	if m.stopped || gen != m.gen {
		m.mu.Unlock()
		return
	}
	m.byDir = map[string]PackInfo{}
	for _, info := range infos {
		m.byDir[info.Dir] = info
	}
	m.listGen++
	m.lists = map[string]PackListResult{}
	m.mu.Unlock()

	post(func() {
		m.Packs.Set(append([]PackInfo{}, infos...))
		m.Loading.Set(false)
		m.Revision.Update(func(v int) int { return v + 1 })
	})
}

func (m *Model) isCurrent(gen int) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return !m.stopped && gen == m.gen
}

// RefreshPack reloads one pack overview (and invalidates its list cache).
func (m *Model) RefreshPack(dir string) {
	dir = cleanAbs(dir)
	libraryGen, packGen, ok := m.beginPackRefresh(dir)
	if ok {
		go m.refreshPack(dir, libraryGen, packGen)
	}
}

// RefreshPackSync reloads one pack synchronously. It is intended for tests.
func (m *Model) RefreshPackSync(dir string) {
	dir = cleanAbs(dir)
	libraryGen, packGen, ok := m.beginPackRefresh(dir)
	if ok {
		m.refreshPack(dir, libraryGen, packGen)
	}
}

func (m *Model) beginPackRefresh(dir string) (int, uint64, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopped {
		return 0, 0, false
	}
	m.packGen[dir]++
	return m.gen, m.packGen[dir], true
}

func (m *Model) refreshPack(dir string, libraryGen int, packGen uint64) {
	ov, err := m.engine.Overview(dir)
	m.mu.Lock()
	if m.stopped || m.gen != libraryGen || m.packGen[dir] != packGen {
		m.mu.Unlock()
		return
	}
	info, ok := m.byDir[dir]
	if !ok {
		m.mu.Unlock()
		m.RefreshAll()
		return
	}
	info.Overview = ov
	info.Err = err
	info.Loaded = true
	m.byDir[dir] = info
	m.listGen++
	delete(m.lists, dir)
	packs := m.snapshotPacksLocked()
	post := m.post
	m.mu.Unlock()
	post(func() {
		if !m.isPackCurrent(dir, libraryGen, packGen) {
			return
		}
		m.Packs.Set(packs)
		m.Revision.Update(func(v int) int { return v + 1 })
	})
}

func (m *Model) isPackCurrent(dir string, libraryGen int, packGen uint64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return !m.stopped && m.gen == libraryGen && m.packGen[dir] == packGen
}

func (m *Model) snapshotPacksLocked() []PackInfo {
	out := make([]PackInfo, 0, len(m.packs))
	for _, p := range m.packs {
		info, ok := m.byDir[p.Dir]
		if !ok {
			info = PackInfo{Dir: p.Dir, Root: p.Root}
		}
		out = append(out, info)
	}
	return out
}

// PacksSnapshot returns the current packs.
func (m *Model) PacksSnapshot() []PackInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.snapshotPacksLocked()
}

// LoadList loads the content list for a pack. It returns cached data when
// available; force reloads from the engine.
func (m *Model) LoadList(dir string, force bool) PackListResult {
	dir = cleanAbs(dir)
	m.mu.Lock()
	if !force {
		if cached, ok := m.lists[dir]; ok && cached.Loaded {
			m.mu.Unlock()
			return cached
		}
	}
	gen := m.listGen
	m.mu.Unlock()

	res, warnings, err := m.engine.List(app.ListRequest{WorkDir: dir})
	out := PackListResult{Dir: dir, List: res, Warnings: warnings, Err: err, Loaded: true}
	m.mu.Lock()
	// Not when the pack changed while it was read.
	if gen == m.listGen {
		m.lists[dir] = out
	}
	m.mu.Unlock()
	return out
}

// InvalidateList drops cached list for dir.
func (m *Model) InvalidateList(dir string) {
	m.mu.Lock()
	m.listGen++
	delete(m.lists, cleanAbs(dir))
	m.mu.Unlock()
}

// LoadWhy loads why data for a key.
func (m *Model) LoadWhy(dir, key string) (app.WhyResult, []model.Warning, error) {
	return m.engine.Why(cleanAbs(dir), key)
}

// SetWatchDisabled disables file watching (useful for tests).
func (m *Model) SetWatchDisabled(v bool) {
	m.watchMu.Lock()
	defer m.watchMu.Unlock()
	m.mu.Lock()
	m.watchDisabled = v
	m.mu.Unlock()
	if v {
		m.watcher.Stop()
	}
}

func (m *Model) restartWatch(gen int) {
	m.watchMu.Lock()
	defer m.watchMu.Unlock()
	m.mu.Lock()
	if m.stopped || m.watchDisabled || gen != m.gen {
		m.mu.Unlock()
		return
	}
	roots := append([]string{}, m.roots...)
	packs := append([]FoundPack{}, m.packs...)
	post := m.post
	m.mu.Unlock()

	dirs := make([]string, 0, len(roots)*2+len(packs))
	for _, r := range roots {
		dirs = append(dirs, RootsForDir(r)...)
	}
	for _, p := range packs {
		dirs = append(dirs, p.Dir)
	}

	status := m.watcher.Start(dirs, func(ev WatchEvent) {
		dir := cleanAbs(ev.Dir)
		post(func() {
			m.handleWatchEvent(dir)
		})
	})
	m.mu.Lock()
	m.watchStatus = status
	m.mu.Unlock()
}

func (m *Model) handleWatchEvent(dir string) {
	m.mu.Lock()
	roots := append([]string{}, m.roots...)
	packs := append([]FoundPack{}, m.packs...)
	m.mu.Unlock()

	// Prefer refreshing a known pack dir, even if it is also a root.
	for _, p := range packs {
		if cleanAbs(p.Dir) == dir {
			m.RefreshPack(dir)
			return
		}
	}
	for _, r := range roots {
		for _, d := range RootsForDir(r) {
			if cleanAbs(d) == dir {
				m.RefreshAll()
				return
			}
		}
	}
	// Unknown dir (e.g. removed/recreated path): rescan.
	m.RefreshAll()
}

// SnapshotRoots returns a copy of the current roots.
func (m *Model) SnapshotRoots() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string{}, m.roots...)
}
