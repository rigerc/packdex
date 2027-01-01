package game

import (
	"context"
	"testing"
	"time"
)

func TestWaitWaitsForLogTrimmer(t *testing.T) {
	done := make(chan struct{})
	close(done)
	trimDone := make(chan struct{})
	g := &Game{dir: t.TempDir(), done: done, trimDone: trimDone}
	result := make(chan error, 1)
	go func() {
		_, err := g.Wait(context.Background())
		result <- err
	}()

	select {
	case err := <-result:
		t.Fatalf("Wait returned before the log trimmer exited: %v", err)
	case <-time.After(20 * time.Millisecond):
	}

	close(trimDone)
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Wait did not return after the log trimmer exited")
	}
}
