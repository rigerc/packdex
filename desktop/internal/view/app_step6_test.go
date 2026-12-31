package view

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"

	"github.com/rigerc/packdex/desktop/internal/engine"
	"github.com/rigerc/packdex/desktop/internal/library"
	"github.com/rigerc/packdex/desktop/internal/tasks"
)

func TestViewPlayTriggersTaskAndShowsGame(t *testing.T) {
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
		Dir: packDir, Name: "My Pack", Minecraft: "1.21.1",
		Loader: model.Loader{Name: "neoforge", Version: "21.1.1"}, Mods: 1, HasLock: true,
	})
	eng.SetList(packDir, app.ListResult{Entries: []app.ListEntry{
		{Key: "sodium", Type: model.TypeMod, Name: "Sodium", Version: "0.6.0", Source: model.Modrinth, Locked: true},
	}}, nil)
	eng.SetWhy(packDir, "sodium", app.WhyResult{Key: "sodium", Requested: true}, nil)
	eng.SetConfig("player_name", app.ConfigEntry{Key: "player_name", Value: "Tester"})

	playCalled := make(chan app.PlayRequest, 1)
	eng.PlayFn = func(_ context.Context, req app.PlayRequest) (app.PlayResult, []model.Warning, error) {
		playCalled <- req
		return app.PlayResult{
			Launcher: string(model.LauncherPackdex), Path: filepath.Join(packDir, "run", "client"), Minecraft: "1.21.1",
			Started: true, Game: &app.PlayGame{Player: "Tester", Log: filepath.Join(packDir, "run", "client", "latest.log"), PID: 1234},
		}, nil, nil
	}
	eng.GameStatusFn = func(dir string) (app.GameStatusResult, error) {
		return app.GameStatusResult{Dir: filepath.Join(dir, "run", "client"), Running: true, PID: 1234, Log: filepath.Join(dir, "run", "client", "latest.log")}, nil
	}

	m := library.NewModel(eng, store)
	m.SetWatchDisabled(true)
	m.RefreshAllSync()
	m.LoadList(packDir, true)
	taskMgr := tasks.NewManager(3)

	v := New(m, eng, taskMgr)
	v.PickFolder = func() (string, error) { return "", nil }

	tt := ui.NewTester(func() { v.View() }, 1100, 720)
	tt.Frame()
	waitForText(t, tt, "My Pack")

	if err := tt.Click("My Pack"); err != nil {
		t.Fatalf("click pack: %v", err)
	}
	tt.Frame()
	waitForText(t, tt, "Content")
	waitForText(t, tt, "Sodium")

	if err := tt.Click("Play"); err != nil {
		t.Fatalf("click play: %v", err)
	}
	tt.Frame()

	waitForText(t, tt, "Game status")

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
	tt.Frame()
	waitForText(t, tt, "Running")
}

func TestViewActivityShowsTasks(t *testing.T) {
	ui.TakeTurn(t)
	root := t.TempDir()
	packDir := filepath.Join(root, "mypack")
	writePackToml(t, packDir)
	store := filepath.Join(root, "library.json")
	if err := library.Save(store, library.File{Version: 1, Roots: []string{packDir}}); err != nil {
		t.Fatal(err)
	}

	eng := engine.NewFake()
	eng.SetOverview(packDir, app.OverviewResult{Dir: packDir, Name: "My Pack", Minecraft: "1.21.1", Loader: model.Loader{Name: "neoforge", Version: "21.1.1"}, Mods: 1, HasLock: true})
	m := library.NewModel(eng, store)
	m.SetWatchDisabled(true)
	m.RefreshAllSync()

	taskMgr := tasks.NewManager(3)
	done := make(chan struct{})
	taskMgr.Submit(tasks.KindPrepare, packDir, "My Pack", func(_ context.Context, task *tasks.Task) (tasks.Result, error) {
		task.Log("Preparing files")
		<-done
		return tasks.Result{}, nil
	})

	v := New(m, eng, taskMgr)
	tt := ui.NewTester(func() { v.View() }, 1100, 720)
	tt.Frame()

	if err := tt.Click("Activity (1)"); err != nil {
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
	waitForText(t, tt, "succeeded")
}

func TestViewGameScreenShowsStatus(t *testing.T) {
	ui.TakeTurn(t)
	root := t.TempDir()
	packDir := filepath.Join(root, "mypack")
	writePackToml(t, packDir)
	store := filepath.Join(root, "library.json")
	if err := library.Save(store, library.File{Version: 1, Roots: []string{packDir}}); err != nil {
		t.Fatal(err)
	}

	eng := engine.NewFake()
	eng.SetOverview(packDir, app.OverviewResult{Dir: packDir, Name: "My Pack", Minecraft: "1.21.1", Loader: model.Loader{Name: "neoforge", Version: "21.1.1"}, Mods: 1, HasLock: true})
	eng.GameStatusFn = func(dir string) (app.GameStatusResult, error) {
		return app.GameStatusResult{Dir: dir, Running: false, Log: filepath.Join(dir, "run", "client", "latest.log"), CrashReport: filepath.Join(dir, "crash-reports", "crash.txt"), Reasons: []string{"mod jei failed"}}, nil
	}

	m := library.NewModel(eng, store)
	m.SetWatchDisabled(true)
	m.RefreshAllSync()
	taskMgr := tasks.NewManager(3)

	v := New(m, eng, taskMgr)
	tt := ui.NewTester(func() { v.View() }, 1100, 720)
	tt.Frame()

	// Select pack and open game screen via nav.
	if err := tt.Click("My Pack"); err != nil {
		t.Fatalf("click pack: %v", err)
	}
	tt.Frame()
	waitForText(t, tt, "Content")
	if err := tt.Click("Open game"); err != nil {
		t.Fatalf("click game: %v", err)
	}
	tt.Frame()
	waitForText(t, tt, "Game status")
	waitForText(t, tt, "Not running")
	waitForText(t, tt, "mod jei failed")
}
