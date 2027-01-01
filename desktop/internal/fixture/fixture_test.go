package fixture_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"

	"github.com/rigerc/packdex/desktop/internal/fixture"
	"github.com/rigerc/packdex/desktop/internal/tasks"
)

func open(t *testing.T, name string) *fixture.App {
	t.Helper()
	ui.TakeTurn(t)
	a, err := fixture.Open(t.TempDir(), name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	return a
}

func keys(t *testing.T, a *fixture.App) []string {
	t.Helper()
	res, _, err := a.Engine.List(app.ListRequest{WorkDir: a.Dirs[0]})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range res.Entries {
		out = append(out, e.Key)
	}
	return out
}

func TestEveryStateOpens(t *testing.T) {
	for _, s := range fixture.States() {
		t.Run(s.Name, func(t *testing.T) {
			a := open(t, s.Name)
			a.Begin()
			if a.Screen != "all" && !slices.Contains(a.Dirs, a.Screen) {
				t.Errorf("screen %q is not a pack", a.Screen)
			}
			if got := len(a.Library.PacksSnapshot()); got != len(a.Dirs) {
				t.Errorf("%d packs in the library, want %d", got, len(a.Dirs))
			}
			if s.About == "" {
				t.Error("says nothing about itself")
			}
		})
	}
	if _, err := fixture.Open(t.TempDir(), "no-such-state"); err == nil {
		t.Error("an unknown state opened")
	}
}

func TestChangesStay(t *testing.T) {
	a := open(t, "pack")
	ctx, dir := context.Background(), a.Dirs[0]

	preview, _, err := a.Engine.Add(ctx, dir, app.AddOptions{Refs: []string{"jade"}, DryRun: true})
	if err != nil || len(preview.Changes) != 1 || slices.Contains(keys(t, a), "jade") {
		t.Fatalf("a dry run: %+v, %v; %v", preview, err, keys(t, a))
	}
	if _, _, err := a.Engine.Add(ctx, dir, app.AddOptions{Refs: []string{"jade"}}); err != nil || !slices.Contains(keys(t, a), "jade") {
		t.Fatalf("jade was not added: %v; %v", err, keys(t, a))
	}

	// Balm is needed by Waystones and by Jade, so it goes with the last of them.
	if _, _, err := a.Engine.Remove(ctx, dir, []string{"waystones"}); err != nil || !slices.Contains(keys(t, a), "balm") {
		t.Fatalf("balm went too early: %v; %v", err, keys(t, a))
	}
	if _, _, err := a.Engine.Remove(ctx, dir, []string{"jade"}); err != nil || slices.Contains(keys(t, a), "balm") {
		t.Fatalf("balm stays with nothing that needs it: %v; %v", err, keys(t, a))
	}

	check, _, err := a.Engine.Update(ctx, dir, nil, true, false)
	if err != nil || len(check.Changes) == 0 || len(check.Skipped) != 1 {
		t.Fatalf("check = %+v, %v", check, err)
	}
	if _, _, err := a.Engine.Update(ctx, dir, nil, false, false); err != nil {
		t.Fatal(err)
	}
	if again, _, _ := a.Engine.Update(ctx, dir, nil, true, false); len(again.Changes) != 0 {
		t.Errorf("still updates after the update: %+v", again.Changes)
	}
}

func TestNewVersionsNeedTheBlockedEntryDropped(t *testing.T) {
	a := open(t, "pack")
	q := app.VersionsRequest{WorkDir: a.Dirs[0], Minecraft: "1.21.4"}
	if res, _, err := a.Engine.UpdateVersions(context.Background(), q); err == nil || len(res.Blocked) != 1 {
		t.Fatalf("nothing was in the way: %+v, %v", res, err)
	}
	q.DropMissing = true
	if _, _, err := a.Engine.UpdateVersions(context.Background(), q); err != nil {
		t.Fatal(err)
	}
	ov, err := a.Engine.Overview(a.Dirs[0])
	if err != nil || ov.Minecraft != "1.21.4" {
		t.Errorf("overview = %+v, %v", ov, err)
	}
}

func TestOfflineAndSlow(t *testing.T) {
	_, err := open(t, "offline").Engine.Search(context.Background(), "", app.SearchOptions{Type: model.TypeMod})
	if e, ok := errors.AsType[*model.Error](err); !ok || e.Code != model.CodeNetwork {
		t.Errorf("offline search: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if _, err := open(t, "slow").Engine.Search(ctx, "", app.SearchOptions{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("slow search did not wait, or not for the cancel: %v", err)
	}
}

func TestPlayAsksForTheEULA(t *testing.T) {
	a := open(t, "pack")
	q := app.PlayRequest{WorkDir: a.Dirs[0], Confirm: func(context.Context, string) (bool, error) { return false, nil }}
	if _, _, err := a.Engine.Play(context.Background(), q); err == nil {
		t.Error("played without the EULA")
	}
	q.Confirm = func(context.Context, string) (bool, error) { return true, nil }
	if res, _, err := a.Engine.Play(context.Background(), q); err != nil || !res.Started {
		t.Fatalf("play = %+v, %v", res, err)
	}
	if st, _ := a.Engine.GameStatus(a.Dirs[0]); !st.Running {
		t.Error("the game does not run")
	}
	if stopped, _ := a.Engine.StopGame(context.Background(), a.Dirs[0]); !stopped {
		t.Error("the game was not stopped")
	}
}

func TestBusyHasATaskThatWaits(t *testing.T) {
	a := open(t, "busy")
	a.Begin()
	deadline := time.Now().Add(2 * time.Second)
	for {
		count := map[tasks.Status]int{}
		for _, v := range a.Tasks.Snapshots() {
			count[v.Status]++
		}
		if count[tasks.StatusRunning] == 2 && count[tasks.StatusWaiting] == 1 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("tasks: %v", count)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
