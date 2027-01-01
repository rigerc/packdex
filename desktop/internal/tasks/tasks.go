// Package tasks manages desktop task execution for pack actions.
package tasks

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"
)

const (
	messageStarting   = "Starting…"
	messageCancelling = "Cancelling…"
	// maxLogLines is how many lines a task keeps.
	maxLogLines = 500
)

// Kind names the work a task does.
type Kind string

// Task kinds.
const (
	KindPlay    Kind = "play"
	KindPrepare Kind = "prepare"
	KindStop    Kind = "stop"

	// These change the pack's own files, packdex.toml and packdex.lock.
	KindAdd      Kind = "add"
	KindRemove   Kind = "remove"
	KindUpdate   Kind = "update"
	KindVersions Kind = "versions"
	KindPin      Kind = "pin"
	KindPair     Kind = "pair"
	KindEdit     Kind = "edit"
)

// Status is the task lifecycle state.
type Status string

// Task statuses.
const (
	StatusWaiting   Status = "waiting"
	StatusRunning   Status = "running"
	StatusSucceeded Status = "succeeded"
	StatusFailed    Status = "failed"
	StatusCancelled Status = "cancelled"
)

// Result is the outcome of a completed task.
type Result struct {
	Play    *app.PlayResult
	Stopped bool
	// Changes is what a change did to the lock, for the kinds that change a pack.
	Changes []app.Change
	// Summary is a line about what the task did.
	Summary string
	// Install reports whether the pack's game folder should be installed after
	// this task changed pack files.
	Install bool
}

// View is a read-only snapshot of a task for the UI.
type View struct {
	ID       int64
	Kind     Kind
	PackDir  string
	PackName string
	Status   Status
	Message  string
	Log      []string
	// Progress has the numbers of the download that runs, and is zero without one.
	Progress app.Event
	// Err is why the task failed, with what to do about it and what it is about.
	Err     string
	Hint    string
	Entries []string
	Result  Result
	Created time.Time
	Started time.Time
	Ended   time.Time
}

// Label returns a human label for the task kind.
func (k Kind) Label() string {
	switch k {
	case KindPlay:
		return "Play"
	case KindPrepare:
		return "Prepare for offline"
	case KindStop:
		return "Stop game"
	case KindAdd:
		return "Add"
	case KindRemove:
		return "Remove"
	case KindUpdate:
		return "Update"
	case KindVersions:
		return "New versions"
	case KindPin:
		return "Pin"
	case KindPair:
		return "Pair"
	case KindEdit:
		return "Edit"
	default:
		return string(k)
	}
}

// IsTerminal reports whether the status is final.
func (s Status) IsTerminal() bool {
	switch s {
	case StatusSucceeded, StatusFailed, StatusCancelled:
		return true
	default:
		return false
	}
}

// Func is the work a task runs. It may log progress through task.
type Func func(ctx context.Context, task *Task) (Result, error)

// Task is one queued or running unit of work.
type Task struct {
	mu       sync.Mutex
	id       int64
	kind     Kind
	packDir  string
	packName string
	status   Status
	message  string
	log      []string
	progress app.Event
	err      error
	result   Result
	created  time.Time
	started  time.Time
	ended    time.Time
	cancel   context.CancelFunc
	fn       Func
	notify   func()
}

// ID returns the task ID.
func (t *Task) ID() int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.id
}

// SetMessage updates the visible task message.
func (t *Task) SetMessage(msg string) {
	t.mu.Lock()
	t.message = msg
	n := t.notify
	t.mu.Unlock()
	if n != nil {
		n()
	}
}

// Log appends a human-readable line to the task log.
func (t *Task) Log(msg string) {
	msg = strings.TrimSpace(msg)
	if msg == "" {
		return
	}
	t.mu.Lock()
	t.addLogLocked(msg)
	n := t.notify
	t.mu.Unlock()
	if n != nil {
		n()
	}
}

// addLogLocked appends a line and drops the oldest ones over the limit. The
// caller holds mu.
func (t *Task) addLogLocked(line string) {
	t.log = append(t.log, line)
	if over := len(t.log) - maxLogLines; over > 0 {
		t.log = slices.Delete(t.log, 0, over)
	}
	t.message = line
}

// RecordEvent records a progress event: a line for people, which begins
// something new, or the numbers of a download.
func (t *Task) RecordEvent(e app.Event) {
	t.mu.Lock()
	t.progress = app.Event{}
	if e.Message != "" {
		t.addLogLocked(e.Message)
	} else {
		t.progress = e
	}
	n := t.notify
	t.mu.Unlock()
	if n != nil {
		n()
	}
}

// Progress returns an app.Progress that records events on this task.
func (t *Task) Progress() app.Progress {
	return func(e app.Event) { t.RecordEvent(e) }
}

// Snapshot returns a copy of the task state.
func (t *Task) Snapshot() View {
	t.mu.Lock()
	defer t.mu.Unlock()
	v := View{
		ID:       t.id,
		Kind:     t.kind,
		PackDir:  t.packDir,
		PackName: t.packName,
		Status:   t.status,
		Message:  t.message,
		Log:      slices.Clone(t.log),
		Progress: t.progress,
		Result:   t.result,
		Created:  t.created,
		Started:  t.started,
		Ended:    t.ended,
	}
	if t.err != nil {
		v.Err = t.err.Error()
		if e, ok := errors.AsType[*model.Error](t.err); ok {
			v.Hint, v.Entries = e.Hint, slices.Clone(e.Entries)
		}
	}
	return v
}

// Manager runs tasks with per-pack exclusion and a global parallelism limit.
type Manager struct {
	mu       sync.Mutex
	nextID   int64
	tasks    []*Task
	max      int
	onChange func()
	// transitions counts the starts and ends of tasks.
	transitions int
	closed      bool
	running     sync.WaitGroup
}

// NewManager creates a task manager. maxParallel <= 0 defaults to 1.
func NewManager(maxParallel int) *Manager {
	if maxParallel <= 0 {
		maxParallel = 1
	}
	return &Manager{max: maxParallel}
}

// SetOnChange registers a callback invoked when task state changes.
func (m *Manager) SetOnChange(fn func()) {
	m.mu.Lock()
	m.onChange = fn
	m.mu.Unlock()
}

// Submit queues a task for execution.
func (m *Manager) Submit(kind Kind, packDir, packName string, fn Func) *Task {
	packDir = cleanDir(packDir)
	t := &Task{
		kind:     kind,
		packDir:  packDir,
		packName: packName,
		status:   StatusWaiting,
		message:  "Waiting…",
		created:  time.Now(),
		fn:       fn,
		notify:   func() { m.changed() },
	}
	m.mu.Lock()
	m.nextID++
	t.id = m.nextID
	m.tasks = append(m.tasks, t)
	m.transitions++
	if m.closed {
		t.cancelWaitingLocked()
	}
	m.scheduleLocked()
	m.mu.Unlock()
	m.changed()
	return t
}

// Cancel requests cancellation of a waiting or running task.
func (m *Manager) Cancel(id int64) bool {
	m.mu.Lock()
	var target *Task
	for _, t := range m.tasks {
		if t.id == id {
			target = t
			break
		}
	}
	if target == nil {
		m.mu.Unlock()
		return false
	}
	target.mu.Lock()
	status := target.status
	cancel := target.cancel
	switch status {
	case StatusWaiting:
		target.cancelWaitingLocked()
		m.transitions++
	case StatusRunning:
		target.message = messageCancelling
	default:
	}
	target.mu.Unlock()
	m.mu.Unlock()

	switch status {
	case StatusWaiting:
	case StatusRunning:
		cancel()
	default:
		return false
	}
	m.changed()
	return true
}

// cancelWaitingLocked ends a task that has not started. No one else may know the
// task yet, or the caller holds mu.
func (t *Task) cancelWaitingLocked() {
	t.status = StatusCancelled
	t.message = "Cancelled"
	t.ended = time.Now()
}

// CancelPack cancels the waiting and running tasks of a pack that have one of
// these kinds, and reports whether there were any.
func (m *Manager) CancelPack(packDir string, kinds ...Kind) bool {
	packDir = cleanDir(packDir)
	found := false
	for _, v := range m.Snapshots() {
		if v.PackDir == packDir && slices.Contains(kinds, v.Kind) && !v.Status.IsTerminal() {
			found = m.Cancel(v.ID) || found
		}
	}
	return found
}

// Shutdown cancels every task, starts no new one, and waits until the running
// ones have ended, at most for wait. It reports whether they have.
func (m *Manager) Shutdown(wait time.Duration) bool {
	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()
	for _, v := range m.Snapshots() {
		m.Cancel(v.ID)
	}
	done := make(chan struct{})
	go func() {
		m.running.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-time.After(wait):
		return false
	}
}

// Transitions is a number that changes when a task is added, starts or ends, and
// not with its progress.
func (m *Manager) Transitions() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.transitions
}

// IDs returns the task IDs, newest first.
func (m *Manager) IDs() []int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]int64, 0, len(m.tasks))
	for _, t := range slices.Backward(m.tasks) {
		out = append(out, t.id)
	}
	return out
}

// Get returns the snapshot of one task.
func (m *Manager) Get(id int64) (View, bool) {
	m.mu.Lock()
	i := slices.IndexFunc(m.tasks, func(t *Task) bool { return t.id == id })
	if i < 0 {
		m.mu.Unlock()
		return View{}, false
	}
	t := m.tasks[i]
	m.mu.Unlock()
	return t.Snapshot(), true
}

// Snapshots returns task snapshots, newest first.
func (m *Manager) Snapshots() []View {
	m.mu.Lock()
	list := make([]*Task, len(m.tasks))
	copy(list, m.tasks)
	m.mu.Unlock()
	out := make([]View, 0, len(list))
	for i := len(list) - 1; i >= 0; i-- {
		out = append(out, list[i].Snapshot())
	}
	return out
}

// HasRunning reports whether any task is waiting or running.
func (m *Manager) HasRunning() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.tasks {
		t.mu.Lock()
		s := t.status
		t.mu.Unlock()
		if s == StatusWaiting || s == StatusRunning {
			return true
		}
	}
	return false
}

// RunningCount returns the number of waiting or running tasks.
func (m *Manager) RunningCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, t := range m.tasks {
		t.mu.Lock()
		s := t.status
		t.mu.Unlock()
		if s == StatusWaiting || s == StatusRunning {
			n++
		}
	}
	return n
}

// LatestForPack returns the newest task snapshot for a pack.
func (m *Manager) LatestForPack(packDir string) (View, bool) {
	packDir = cleanDir(packDir)
	m.mu.Lock()
	list := make([]*Task, len(m.tasks))
	copy(list, m.tasks)
	m.mu.Unlock()
	for i := len(list) - 1; i >= 0; i-- {
		v := list[i].Snapshot()
		if v.PackDir == packDir {
			return v, true
		}
	}
	return View{}, false
}

// ActiveForPack returns the newest waiting/running task for a pack, if any.
func (m *Manager) ActiveForPack(packDir string) (View, bool) {
	packDir = cleanDir(packDir)
	m.mu.Lock()
	list := make([]*Task, len(m.tasks))
	copy(list, m.tasks)
	m.mu.Unlock()
	for i := len(list) - 1; i >= 0; i-- {
		v := list[i].Snapshot()
		if v.PackDir == packDir && (v.Status == StatusWaiting || v.Status == StatusRunning) {
			return v, true
		}
	}
	return View{}, false
}

func (m *Manager) changed() {
	m.mu.Lock()
	fn := m.onChange
	m.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (m *Manager) scheduleLocked() {
	if m.closed {
		return
	}
	running := 0
	runningPacks := map[string]bool{}
	for _, t := range m.tasks {
		t.mu.Lock()
		s := t.status
		dir := t.packDir
		t.mu.Unlock()
		if s == StatusRunning {
			running++
			runningPacks[dir] = true
		}
	}

	for _, t := range m.tasks {
		t.mu.Lock()
		status := t.status
		dir := t.packDir
		t.mu.Unlock()
		if status != StatusWaiting {
			continue
		}
		if runningPacks[dir] {
			t.mu.Lock()
			t.message = "Waiting for another task on this pack"
			t.mu.Unlock()
			continue
		}
		if running >= m.max {
			t.mu.Lock()
			t.message = "Waiting for other running tasks"
			t.mu.Unlock()
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		t.mu.Lock()
		t.status = StatusRunning
		t.started = time.Now()
		t.message = messageStarting
		t.cancel = cancel
		t.mu.Unlock()
		running++
		runningPacks[dir] = true
		m.transitions++
		m.running.Add(1)
		go func() {
			defer m.running.Done()
			defer cancel()
			m.run(ctx, t)
		}()
	}
}

func (m *Manager) run(ctx context.Context, t *Task) {
	res, err := t.fn(ctx, t)

	t.mu.Lock()
	t.ended = time.Now()
	t.result = res
	t.err = err
	t.progress = app.Event{}
	switch {
	case err == nil:
		t.status = StatusSucceeded
		if t.message == "" || t.message == messageStarting || t.message == messageCancelling {
			t.message = "Done"
		}
	case ctx.Err() != nil:
		// The task was cancelled by the manager. Treat as cancelled.
		t.status = StatusCancelled
		t.message = "Cancelled"
		t.err = err
	default:
		t.status = StatusFailed
		t.message = err.Error()
	}
	t.mu.Unlock()

	m.mu.Lock()
	m.transitions++
	m.scheduleLocked()
	m.mu.Unlock()
	m.changed()
}

func cleanDir(dir string) string {
	if dir == "" {
		return ""
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return filepath.Clean(dir)
	}
	return filepath.Clean(abs)
}

// ChangesPack reports whether a task of this kind writes packdex.toml or
// packdex.lock, which the screens of that pack have to read again.
func (k Kind) ChangesPack() bool {
	switch k {
	case KindAdd, KindRemove, KindUpdate, KindVersions, KindPin, KindPair, KindEdit:
		return true
	default:
		return false
	}
}
