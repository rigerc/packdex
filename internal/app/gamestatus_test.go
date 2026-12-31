package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/rigerc/packdex/internal/game"
	"github.com/rigerc/packdex/internal/model"
)

func TestGameStatusNeverPlayed(t *testing.T) {
	s := newPlaySetup(t, playManifest, "")
	d := s.deps()
	res, err := d.GameStatus(s.pack)
	if err != nil {
		t.Fatal(err)
	}
	if res.Dir != s.folder() || res.Running || res.PID != 0 || !res.Started.IsZero() ||
		res.Log != game.LogPath(s.folder()) || res.CrashReport != "" || res.Reasons != nil {
		t.Errorf("status %+v", res)
	}
	// A folder inside the pack chooses the same pack.
	if inside, err := d.GameStatus(filepath.Join(s.pack, "files", "client")); err != nil || inside.Dir != res.Dir || inside.Log != res.Log {
		t.Errorf("inside %+v %v", inside, err)
	}
}

func TestGameStatusCrashReport(t *testing.T) {
	s := newPlaySetup(t, playManifest, "")
	older := filepath.Join(s.folder(), "crash-reports", "crash-2026-01-01_00.00.00-client.txt")
	newer := filepath.Join(s.folder(), "crash-reports", "crash-2026-01-02_00.00.00-client.txt")
	report := "---- Minecraft Crash Report ----\nDescription: Unexpected error\n\n" +
		"java.lang.NullPointerException: boom\n" +
		"\tat TRANSFORMER/create@6.0.10/com.simibubi.create.Create.tick(Create.java:1) ~[create-1.21.1-6.0.10.jar%23826!/:?] {re:classloading}\n" +
		"\n-- System Details --\nDetails:\n\tMod List: \n" +
		"\t\tcreate-1.21.1-6.0.10.jar |Create |create |6.0.10 |Manifest: NOSIGNATURE\n"
	writeTest(t, older, []byte("Description: old"), 0o600)
	writeTest(t, newer, []byte(report), 0o600)
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(older, past, past); err != nil {
		t.Fatal(err)
	}
	res, err := s.deps().GameStatus(s.pack)
	if err != nil {
		t.Fatal(err)
	}
	wantReasons := []string{
		"Unexpected error: java.lang.NullPointerException: boom",
		"Suspected mod: create (create-1.21.1-6.0.10.jar)",
	}
	if res.Running || res.CrashReport != newer || !slices.Equal(res.Reasons, wantReasons) {
		t.Errorf("status %+v", res)
	}
}

func TestGameStatusPackErrors(t *testing.T) {
	s := newPlaySetup(t, playManifest, "")
	if _, err := s.deps().GameStatus(t.TempDir()); model.CodeOf(err) != model.CodePackNotFound {
		t.Errorf("missing pack: %v", err)
	}
	bad := t.TempDir()
	writeTest(t, filepath.Join(bad, "packdex.toml"), []byte("format = 1\n[mods\n"), 0o600)
	if _, err := s.deps().GameStatus(bad); model.CodeOf(err) != model.CodeManifestInvalid {
		t.Errorf("invalid pack: %v", err)
	}
	if stopped, err := s.deps().StopGame(context.Background(), t.TempDir()); stopped || model.CodeOf(err) != model.CodePackNotFound {
		t.Errorf("stop missing pack: %v %v", stopped, err)
	}
}

func TestGameStatusNotRunningStopAndCancel(t *testing.T) {
	s := newPlaySetup(t, playManifest, "")
	d := s.deps()
	stopped, err := d.StopGame(context.Background(), s.pack)
	if stopped || err != nil {
		t.Fatalf("stop before play: %v %v", stopped, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if stopped, err := d.StopGame(ctx, s.pack); stopped || !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled stop: %v %v", stopped, err)
	}
}

func TestGameStatusRepeatAndParallel(t *testing.T) {
	s := newPlaySetup(t, playManifest, "")
	d := s.deps()
	first, err := d.GameStatus(s.pack)
	if err != nil {
		t.Fatal(err)
	}
	second, err := d.GameStatus(s.pack)
	if err != nil || second.Dir != first.Dir || second.Running != first.Running || second.PID != first.PID ||
		!second.Started.Equal(first.Started) || second.Log != first.Log ||
		second.CrashReport != first.CrashReport || !slices.Equal(second.Reasons, first.Reasons) {
		t.Fatalf("second %+v %v, first %+v", second, err, first)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := d.GameStatus(s.pack)
			if err != nil {
				t.Errorf("parallel: %v", err)
				return
			}
			if got.Dir != first.Dir || got.Running != first.Running || got.Log != first.Log || got.CrashReport != first.CrashReport || !got.Started.Equal(first.Started) {
				t.Errorf("parallel %+v, want %+v", got, first)
			}
		}()
	}
	wg.Wait()
}
