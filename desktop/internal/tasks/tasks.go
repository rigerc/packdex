// Package tasks manages desktop task execution for pack actions.
package tasks

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rigerc/packdex/internal/app"
)

// Kind names the work a task does.
type Kind string

// Task kinds.
const (
	KindPlay    Kind = "play"
	KindPrepare Kind = "prepare"
	KindStop    Kind = "stop"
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
	Events   []app.Event
	Err      string
	Result   Result
	Created  time.Time
	Started  time.Time
	Ended    time.Time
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
	events   []app.Event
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
	t.log = append(t.log, msg)
	t.message = msg
	n := t.notify
	t.mu.Unlock()
	if n != nil {
		n()
	}
}

// RecordEvent records a progress event and updates the message when present.
func (t *Task) RecordEvent(e app.Event) {
	t.mu.Lock()
	t.events = append(t.events, e)
	if e.Message != "" {
		t.log = append(t.log, e.Message)
		t.message = e.Message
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
		Events:   slices.Clone(t.events),
		Err:      "",
		Result:   t.result,
		Created:  t.created,
		Started:  t.started,
		Ended:    t.ended,
	}
	if t.err != nil {
		v.Err = t.err.Error()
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
		message:  "Waiting...",
		created:  time.Now(),
		fn:       fn,
		notify:   func() { m.changed() },
	}
	m.mu.Lock()
	m.nextID++
	t.id = m.nextID
	m.tasks = append(m.tasks, t)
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
	if status == StatusWaiting {
		target.status = StatusCancelled
		target.message = "Cancelled"
		target.ended = time.Now()
	}
	target.mu.Unlock()
	m.mu.Unlock()

	if status == StatusWaiting {
		m.changed()
		return true
	}
	if status == StatusRunning && cancel != nil {
		cancel()
		return true
	}
	return false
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
		t.message = "Starting..."
		t.cancel = cancel
		t.mu.Unlock()
		running++
		runningPacks[dir] = true
		go m.run(ctx, t)
	}
}

func (m *Manager) run(ctx context.Context, t *Task) {
	res, err := t.fn(ctx, t)

	t.mu.Lock()
	t.ended = time.Now()
	t.result = res
	t.err = err
	switch {
	case err == nil:
		t.status = StatusSucceeded
		if t.message == "" || t.message == "Starting..." || t.message == "Cancelling..." {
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
