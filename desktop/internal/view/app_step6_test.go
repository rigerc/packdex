package view

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"

	"github.com/rigerc/packdex/desktop/internal/tasks"
)

func TestViewPlayTriggersTaskAndShowsGame(t *testing.T) {
	a := libraryOf(t, myPack(
		app.ListEntry{Key: "sodium", Type: model.TypeMod, Name: "Sodium", Version: "0.6.0", Source: model.Modrinth, Locked: true},
	))
	eng, packDir := a.Engine, a.Dirs[0]

	playCalled := make(chan app.PlayRequest, 1)
	var started atomic.Bool
	eng.PlayFn = func(_ context.Context, req app.PlayRequest) (app.PlayResult, []model.Warning, error) {
		started.Store(true)
		playCalled <- req
		return app.PlayResult{
			Launcher: string(model.LauncherPackdex), Path: filepath.Join(packDir, "run", "client"), Minecraft: "1.21.1",
			Started: true, Game: &app.PlayGame{Player: "Tester", Log: filepath.Join(packDir, "run", "client", "latest.log"), PID: 1234},
		}, nil, nil
	}
	eng.GameStatusFn = func(dir string) (app.GameStatusResult, error) {
		return app.GameStatusResult{Dir: filepath.Join(dir, "run", "client"), Running: started.Load(), PID: 1234, Log: filepath.Join(dir, "run", "client", "latest.log")}, nil
	}

	taskMgr := a.Tasks

	v := New(a.Library, eng, taskMgr)
	v.PickFolder = func() (string, error) { return "", nil }

	tt := ui.NewTester(func() { v.View() }, 1100, 720)
	tt.Frame()
	waitForText(t, tt, "My Pack")

	if err := tt.Click("My Pack"); err != nil {
		t.Fatalf("click pack: %v", err)
	}
	tt.Frame()
	waitForText(t, tt, "About this pack")
	waitForText(t, tt, "Sodium")

	if err := tt.Click("Play"); err != nil {
		t.Fatalf("click play: %v", err)
	}
	tt.Frame()

	waitForText(t, tt, "Game")

	select {
	case req := <-playCalled:
		if !req.Detach {
			t.Fatalf("expected detached play, got %+v", req)
		}
		if req.Launcher != string(model.LauncherPackdex) {
			t.Fatalf("launcher = %q", req.Launcher)
		}
		if req.Prepare {
			t.Fatalf("prepare should be false for play")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("play was not called")
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		snaps := taskMgr.Snapshots()
		if len(snaps) > 0 && snaps[0].Status == tasks.StatusSucceeded {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	snaps := taskMgr.Snapshots()
	if len(snaps) == 0 || snaps[0].Status != tasks.StatusSucceeded {
		t.Fatalf("task not succeeded: %+v", snaps)
	}
	v.TaskRev.Update(func(x int) int { return x + 1 }) // as the window does after a task
	tt.Frame()
	waitForText(t, tt, "Running")
}

func TestViewActivityShowsTasks(t *testing.T) {
	a := libraryOf(t, myPack())
	taskMgr, packDir := a.Tasks, a.Dirs[0]
	done := make(chan struct{})
	taskMgr.Submit(tasks.KindPrepare, packDir, "My Pack", func(_ context.Context, task *tasks.Task) (tasks.Result, error) {
		task.Log("Preparing files")
		<-done
		return tasks.Result{}, nil
	})

	v := New(a.Library, a.Engine, taskMgr)
	tt := ui.NewTester(func() { v.View() }, 1100, 720)
	tt.Frame()

	if err := tt.Click("Activity"); err != nil {
		t.Fatalf("click activity: %v", err)
	}
	tt.Frame()
	waitForText(t, tt, "My Pack")
	waitForText(t, tt, "Prepare for offline")
	waitForText(t, tt, "Preparing files")

	close(done)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		snaps := taskMgr.Snapshots()
		if len(snaps) > 0 && snaps[0].Status == tasks.StatusSucceeded {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if v.TaskRev != nil {
		v.TaskRev.Update(func(x int) int { return x + 1 })
	}
	tt.Frame()
	waitForText(t, tt, "Done")
}

func TestViewGameScreenShowsStatus(t *testing.T) {
	a := libraryOf(t, myPack())
	eng := a.Engine
	eng.GameStatusFn = func(dir string) (app.GameStatusResult, error) {
		return app.GameStatusResult{Dir: dir, Running: false, Log: filepath.Join(dir, "run", "client", "latest.log"), CrashReport: filepath.Join(dir, "crash-reports", "crash.txt"), Reasons: []string{"mod jei failed"}}, nil
	}

	v := New(a.Library, eng, a.Tasks)
	tt := ui.NewTester(func() { v.View() }, 1100, 720)
	tt.Frame()

	// Select pack and open game screen via nav.
	if err := tt.Click("My Pack"); err != nil {
		t.Fatalf("click pack: %v", err)
	}
	tt.Frame()
	waitForText(t, tt, "About this pack")
	if err := tt.Click("Game"); err != nil {
		t.Fatalf("click game: %v", err)
	}
	tt.Frame()
	waitForText(t, tt, "Game")
	waitForText(t, tt, "The last game did not end well")
	waitForText(t, tt, "mod jei failed")
}
