//go:build linux

package app

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/rigerc/packdex/internal/game"
)

func TestGameStatusRunningAndStop(t *testing.T) {
	s := newPlaySetup(t, playManifest, "")
	q := s.request("hang")
	q.Detach = true
	started, err := s.play(q)
	if err != nil || !started.Started || started.Game == nil || started.Game.PID <= 1 {
		t.Fatalf("detached start: %+v %v", started, err)
	}
	d := s.deps()
	status, err := d.GameStatus(s.pack)
	if err != nil {
		t.Fatal(err)
	}
	if !status.Running || status.PID != started.Game.PID || status.Started.IsZero() ||
		status.Started.After(time.Now().Add(time.Minute)) || status.Log != started.Game.Log ||
		status.Dir != s.folder() || status.CrashReport != "" || status.Reasons != nil {
		t.Fatalf("status %+v, game %+v", status, started.Game)
	}
	// Several readers see the same running game.
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := d.GameStatus(s.pack)
			if err != nil || !got.Running || got.PID != status.PID || got.Log != status.Log || !got.Started.Equal(status.Started) {
				t.Errorf("parallel status %+v %v", got, err)
			}
		}()
	}
	wg.Wait()

	stopped, err := d.StopGame(context.Background(), s.pack)
	if err != nil || !stopped {
		t.Fatalf("stop: %v %v", stopped, err)
	}
	after, err := d.GameStatus(s.pack)
	if err != nil || after.Running || after.PID != 0 || !after.Started.IsZero() || after.Log != game.LogPath(s.folder()) {
		t.Fatalf("after stop %+v %v", after, err)
	}
	stopped, err = d.StopGame(context.Background(), s.pack)
	if err != nil || stopped {
		t.Errorf("stop again: %v %v", stopped, err)
	}
}
