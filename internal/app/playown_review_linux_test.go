//go:build linux

package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rigerc/packdex/internal/install"
	"github.com/rigerc/packdex/internal/java"
	"github.com/rigerc/packdex/internal/model"
)

// A caller that gives no environment still gets a game with a display, and
// without packdex's credentials.
func TestPlayOwnWithoutEnvironment(t *testing.T) {
	s := newPlaySetup(t, playManifest, "")
	q := s.request("")
	q.Prepare = true
	if _, err := s.play(q); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DISPLAY", ":99")
	t.Setenv("CURSEFORGE_API_KEY", "secret")
	program := filepath.Join(t.TempDir(), "java")
	writeTest(t, program, []byte("#!/bin/sh\n/usr/bin/env > env.seen\n"), 0o700)
	s.findJava = func(_ context.Context, q java.Query) (java.Java, []model.Warning, error) {
		return java.Java{Path: program, Major: q.Major, Version: "fake"}, nil, nil
	}
	q = s.request("")
	q.Environ = nil
	if _, err := s.play(q); err != nil {
		t.Fatal(err)
	}
	seen, err := os.ReadFile(filepath.Join(s.folder(), "env.seen"))
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(string(seen), "\n"); !slices.Contains(lines, "DISPLAY=:99") || strings.Contains(string(seen), "secret") {
		t.Errorf("environment %q", lines)
	}
}

// waitForEnd returns the status once the end of the last game is noted.
func waitForEnd(t *testing.T, s *playSetup) GameStatusResult {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		status, err := s.deps().GameStatus(s.pack)
		if err != nil {
			t.Fatal(err)
		}
		if status.Last != nil && !status.Last.Ended.IsZero() {
			return status
		}
		if time.Now().After(deadline) {
			t.Fatalf("no end: %+v", status)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// The end of a detached game is told, and a report of an earlier game is not
// taken for one of it.
func TestGameStatusAfterDetachedGame(t *testing.T) {
	s := newPlaySetup(t, playManifest, "")
	old := filepath.Join(s.folder(), "crash-reports", "crash-2020-01-01_00.00.00-client.txt")
	writeTest(t, old, []byte("Description: Old problem\n\njava.lang.Error: fixed long ago\n"), 0o600)
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		mode   string
		code   int
		failed bool
		report bool
	}{{"exit", 4, true, false}, {"", 0, false, false}, {"crash", 3, true, true}} {
		q := s.request(c.mode)
		q.Detach = true
		if _, err := s.play(q); err != nil {
			t.Fatal(err)
		}
		status := waitForEnd(t, s)
		if last := status.Last; status.Running || last.ExitCode == nil || *last.ExitCode != c.code || last.Failed != c.failed || last.Stopped {
			t.Errorf("%q: %+v", c.mode, last)
		}
		if (status.CrashReport != "") != c.report || status.CrashReport == old || (len(status.Reasons) > 0) != c.report {
			t.Errorf("%q: report %q, reasons %q", c.mode, status.CrashReport, status.Reasons)
		}
	}
}

// While play prepares, no install may change the game folder.
func TestPlayOwnHoldsTheGameFolder(t *testing.T) {
	s := newPlaySetup(t, playManifest, "")
	d := s.deps()
	inner, tried := d.findJava, false
	d.findJava = func(ctx context.Context, q java.Query) (java.Java, []model.Warning, error) {
		tried = true
		if held, err := install.Acquire(s.folder()); model.CodeOf(err) != model.CodeConflict {
			t.Errorf("another install got the folder: %v %v", held, err)
		}
		return inner(ctx, q)
	}
	if res, _, err := d.Play(context.Background(), s.request("")); err != nil || !res.Started || !tried {
		t.Fatalf("%+v %v", res, err)
	}
	held, err := install.Acquire(s.folder())
	if err != nil {
		t.Fatal("the folder is still held:", err)
	}
	if err := held.Close(); err != nil {
		t.Fatal(err)
	}
}

// The question comes last: a yes is not followed by a failure of another check.
func TestPlayOwnAsksForTheEULALast(t *testing.T) {
	s := newPlaySetup(t, playManifest, "")
	q := s.request("")
	q.AcceptEULA, q.Frozen = false, true
	q.Confirm = func(context.Context, string) (bool, error) {
		t.Error("asked although the lock is stale")
		return true, nil
	}
	if _, err := s.play(q); model.CodeOf(err) != model.CodeLockStale {
		t.Fatal(err)
	}
}
