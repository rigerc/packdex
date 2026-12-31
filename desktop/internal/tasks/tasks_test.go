package tasks

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"
)

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !cond() {
		t.Fatal("condition not met")
	}
}

func TestManagerRunsTask(t *testing.T) {
	m := NewManager(3)
	done := make(chan struct{})
	task := m.Submit(KindPrepare, "/tmp/pack", "Pack", func(_ context.Context, task *Task) (Result, error) {
		task.Log("hello")
		close(done)
		return Result{}, nil
	})
	<-done
	waitFor(t, func() bool { return task.Snapshot().Status == StatusSucceeded })
	v := task.Snapshot()
	if v.Message != "hello" {
		t.Fatalf("message = %q", v.Message)
	}
	if len(v.Log) != 1 || v.Log[0] != "hello" {
		t.Fatalf("log = %v", v.Log)
	}
}

func TestManagerPerPackExclusive(t *testing.T) {
	m := NewManager(3)
	started := make(chan string, 2)
	release := make(chan struct{})

	t1 := m.Submit(KindPlay, "/tmp/pack-a", "A", func(_ context.Context, _ *Task) (Result, error) {
		started <- "a1"
		<-release
		return Result{}, nil
	})
	t2 := m.Submit(KindPrepare, "/tmp/pack-a", "A", func(_ context.Context, _ *Task) (Result, error) {
		started <- "a2"
		return Result{}, nil
	})

	got := <-started
	if got != "a1" {
		t.Fatalf("first started = %q", got)
	}
	// t2 should be waiting because same pack.
	time.Sleep(50 * time.Millisecond)
	s2 := t2.Snapshot()
	if s2.Status != StatusWaiting {
		t.Fatalf("second status = %s, want waiting", s2.Status)
	}
	if s2.Message == "" {
		t.Fatalf("waiting task should explain why")
	}

	close(release)
	waitFor(t, func() bool { return t1.Snapshot().Status == StatusSucceeded })
	waitFor(t, func() bool { return t2.Snapshot().Status == StatusSucceeded })
}

func TestManagerGlobalMaxParallel(t *testing.T) {
	m := NewManager(2)
	release := make(chan struct{})
	var running atomic.Int32
	var maxSeen atomic.Int32

	mk := func(dir string) {
		m.Submit(KindPrepare, dir, dir, func(_ context.Context, _ *Task) (Result, error) {
			n := running.Add(1)
			for {
				old := maxSeen.Load()
				if n <= old || maxSeen.CompareAndSwap(old, n) {
					break
				}
			}
			<-release
			running.Add(-1)
			return Result{}, nil
		})
	}
	mk("/tmp/p1")
	mk("/tmp/p2")
	mk("/tmp/p3")

	waitFor(t, func() bool { return running.Load() == 2 })
	time.Sleep(50 * time.Millisecond)
	if running.Load() != 2 {
		t.Fatalf("running = %d, want 2", running.Load())
	}
	if maxSeen.Load() > 2 {
		t.Fatalf("max parallel = %d", maxSeen.Load())
	}
	close(release)
	waitFor(t, func() bool { return !m.HasRunning() })
	if maxSeen.Load() != 2 {
		t.Fatalf("max parallel = %d, want 2", maxSeen.Load())
	}
}

func TestManagerCancelRunning(t *testing.T) {
	m := NewManager(3)
	started := make(chan struct{})
	t1 := m.Submit(KindPrepare, "/tmp/pack", "Pack", func(ctx context.Context, _ *Task) (Result, error) {
		close(started)
		<-ctx.Done()
		return Result{}, ctx.Err()
	})
	<-started
	if !m.Cancel(t1.ID()) {
		t.Fatal("cancel returned false")
	}
	waitFor(t, func() bool { return t1.Snapshot().Status == StatusCancelled })
}

func TestManagerCancelWaitingStartsNext(t *testing.T) {
	m := NewManager(1)
	release := make(chan struct{})
	t1 := m.Submit(KindPrepare, "/tmp/p1", "P1", func(_ context.Context, _ *Task) (Result, error) {
		<-release
		return Result{}, nil
	})
	waitFor(t, func() bool { return t1.Snapshot().Status == StatusRunning })

	t2 := m.Submit(KindPrepare, "/tmp/p2", "P2", func(_ context.Context, _ *Task) (Result, error) {
		return Result{}, nil
	})
	// t2 waits due to global limit (max 1)
	waitFor(t, func() bool { return t2.Snapshot().Status == StatusWaiting })

	if !m.Cancel(t2.ID()) {
		t.Fatal("cancel waiting returned false")
	}
	waitFor(t, func() bool { return t2.Snapshot().Status == StatusCancelled })

	// After t1 finishes, no deadlock and manager is idle.
	close(release)
	waitFor(t, func() bool { return t1.Snapshot().Status == StatusSucceeded })
}

func TestManagerCancelWaitingSamePackStartsNext(t *testing.T) {
	m := NewManager(3)
	release := make(chan struct{})
	t1 := m.Submit(KindPrepare, "/tmp/p1", "P1", func(_ context.Context, _ *Task) (Result, error) {
		<-release
		return Result{}, nil
	})
	waitFor(t, func() bool { return t1.Snapshot().Status == StatusRunning })

	t2 := m.Submit(KindPrepare, "/tmp/p1", "P1", func(_ context.Context, _ *Task) (Result, error) {
		return Result{}, nil
	})
	waitFor(t, func() bool {
		v := t2.Snapshot()
		return v.Status == StatusWaiting && v.Message != ""
	})

	if !m.Cancel(t2.ID()) {
		t.Fatal("cancel returned false")
	}
	waitFor(t, func() bool { return t2.Snapshot().Status == StatusCancelled })
	close(release)
	waitFor(t, func() bool { return t1.Snapshot().Status == StatusSucceeded })
}

func TestManagerFailure(t *testing.T) {
	m := NewManager(3)
	boom := errors.New("boom")
	task := m.Submit(KindPrepare, "/tmp/p1", "P1", func(_ context.Context, _ *Task) (Result, error) {
		return Result{}, boom
	})
	waitFor(t, func() bool { return task.Snapshot().Status == StatusFailed })
	v := task.Snapshot()
	if v.Err != "boom" {
		t.Fatalf("err = %q", v.Err)
	}
}

func TestManagerSnapshotsNewestFirst(t *testing.T) {
	m := NewManager(1)
	release := make(chan struct{})
	m.Submit(KindPrepare, "/tmp/p1", "P1", func(_ context.Context, _ *Task) (Result, error) {
		<-release
		return Result{}, nil
	})
	m.Submit(KindPrepare, "/tmp/p2", "P2", func(_ context.Context, _ *Task) (Result, error) {
		return Result{}, nil
	})
	close(release)
	waitFor(t, func() bool { return !m.HasRunning() })
	snaps := m.Snapshots()
	if len(snaps) != 2 {
		t.Fatalf("len = %d", len(snaps))
	}
	if snaps[0].ID <= snaps[1].ID {
		t.Fatalf("expected newest first: %+v", snaps)
	}
}

func TestManagerLatestForPack(t *testing.T) {
	m := NewManager(1)
	release := make(chan struct{})
	m.Submit(KindPrepare, "/tmp/p1", "P1", func(_ context.Context, _ *Task) (Result, error) {
		<-release
		return Result{}, nil
	})
	t2 := m.Submit(KindPlay, "/tmp/p1", "P1", func(_ context.Context, _ *Task) (Result, error) {
		return Result{}, nil
	})
	_ = t2
	latest, ok := m.LatestForPack("/tmp/p1")
	if !ok || latest.Kind != KindPlay {
		t.Fatalf("latest = %+v ok=%v", latest, ok)
	}
	close(release)
	waitFor(t, func() bool { return !m.HasRunning() })
}

func TestManagerCancelPack(t *testing.T) {
	m := NewManager(2)
	block := func(ctx context.Context, _ *Task) (Result, error) {
		<-ctx.Done()
		return Result{}, ctx.Err()
	}
	running := m.Submit(KindPlay, "/a", "a", block)
	waiting := m.Submit(KindPrepare, "/a", "a", block)
	other := m.Submit(KindPlay, "/b", "b", block)
	before := m.Transitions()
	if !m.CancelPack("/a", KindPlay, KindPrepare) || m.CancelPack("/c", KindPlay) {
		t.Error("wrong answer")
	}
	deadline := time.Now().Add(5 * time.Second)
	for !running.Snapshot().Status.IsTerminal() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if running.Snapshot().Status != StatusCancelled || waiting.Snapshot().Status != StatusCancelled ||
		other.Snapshot().Status != StatusRunning || m.Transitions() == before {
		t.Errorf("%+v", m.Snapshots())
	}
	if !m.Shutdown(5 * time.Second) {
		t.Error("a task did not end")
	}
}

func TestManagerShutdown(t *testing.T) {
	m := NewManager(1)
	cleaned := false
	m.Submit(KindPlay, "/a", "a", func(ctx context.Context, _ *Task) (Result, error) {
		<-ctx.Done()
		time.Sleep(20 * time.Millisecond)
		cleaned = true
		return Result{}, ctx.Err()
	})
	waiting := m.Submit(KindPlay, "/b", "b", func(context.Context, *Task) (Result, error) {
		t.Error("a waiting task started")
		return Result{}, nil
	})
	if !m.Shutdown(5*time.Second) || !cleaned || waiting.Snapshot().Status != StatusCancelled || m.HasRunning() {
		t.Errorf("cleaned %v, %+v", cleaned, m.Snapshots())
	}
	if late := m.Submit(KindPlay, "/c", "c", nil); late.Snapshot().Status != StatusCancelled {
		t.Errorf("a late task: %+v", late.Snapshot())
	}

	stuck := NewManager(1)
	release := make(chan struct{})
	defer close(release)
	stuck.Submit(KindPlay, "/a", "a", func(context.Context, *Task) (Result, error) {
		<-release
		return Result{}, nil
	})
	if stuck.Shutdown(10 * time.Millisecond) {
		t.Error("a task that goes on has ended")
	}
}

func TestTaskProgressAndHint(t *testing.T) {
	m := NewManager(1)
	said, seen := make(chan struct{}), make(chan struct{})
	task := m.Submit(KindPlay, "/a", "a", func(_ context.Context, task *Task) (Result, error) {
		report := task.Progress()
		for i := range maxLogLines + 10 {
			report(app.Event{Message: fmt.Sprint("line ", i)})
		}
		report(app.Event{Done: 2, Total: 5})
		close(said)
		<-seen
		return Result{}, &model.Error{Code: model.CodeConflict, Message: "no", Hint: "do this", Entries: []string{"jei"}}
	})
	<-said
	v := task.Snapshot()
	if v.Progress.Done != 2 || v.Progress.Total != 5 || len(v.Log) != maxLogLines || v.Log[len(v.Log)-1] != v.Message {
		t.Errorf("progress %+v, %d lines, message %q", v.Progress, len(v.Log), v.Message)
	}
	close(seen)
	m.running.Wait()
	if v := task.Snapshot(); v.Err != "no" || v.Hint != "do this" || len(v.Entries) != 1 || v.Progress.Total != 0 {
		t.Errorf("%+v", v)
	}
}

func TestKindsThatChangeAPack(t *testing.T) {
	for _, k := range []Kind{KindAdd, KindRemove, KindUpdate, KindVersions, KindPin, KindPair, KindEdit} {
		if !k.ChangesPack() || k.Label() == string(k) {
			t.Errorf("%s: changes = %t, label %q", k, k.ChangesPack(), k.Label())
		}
	}
	for _, k := range []Kind{KindPlay, KindPrepare, KindStop} {
		if k.ChangesPack() {
			t.Errorf("%s changes a pack", k)
		}
	}
}
