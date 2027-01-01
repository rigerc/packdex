package library

import (
	"context"
	"io"
	"sync"

	"github.com/egoist/mygo"
)

// WatchEvent reports a watched directory change.
type WatchEvent struct {
	// Dir is the watched directory that changed.
	Dir string
}

// WatchStatus reports whether directory watching is active.
type WatchStatus struct {
	Watching int
	Failed   int
	Err      error
}

type directoryWatcher interface {
	Start(dirs []string, onEvent func(WatchEvent)) WatchStatus
	Stop()
}

// Watcher watches directories and reports changes. It is safe to restart.
type Watcher struct {
	mu     sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
}

// Start begins watching dirs. onEvent is called from a background goroutine;
// callers must marshal to the main thread if needed.
func (w *Watcher) Start(dirs []string, onEvent func(WatchEvent)) WatchStatus {
	w.Stop()
	if len(dirs) == 0 || onEvent == nil {
		return WatchStatus{}
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	w.mu.Lock()
	w.cancel = cancel
	w.done = done
	w.mu.Unlock()

	seen := map[string]bool{}
	var uniq []string
	for _, d := range dirs {
		d = cleanAbs(d)
		if d == "" || seen[d] {
			continue
		}
		seen[d] = true
		uniq = append(uniq, d)
	}

	var (
		wg     sync.WaitGroup
		status WatchStatus
	)
	for _, dir := range uniq {
		watcher, err := mygo.WatchFiles(ctx, dir, mygo.FileWatchOptions{})
		if err != nil {
			status.Failed++
			status.Err = err
			continue
		}
		status.Watching++
		wg.Add(1)
		go func(dir string, watcher *mygo.FileWatcher) {
			defer wg.Done()
			defer func() { _ = watcher.Close() }()
			for {
				_, err := watcher.Next(ctx)
				if err != nil {
					if err == io.EOF || ctx.Err() != nil {
						return
					}
					// Transient/unknown error: stop this watcher.
					return
				}
				onEvent(WatchEvent{Dir: dir})
			}
		}(dir, watcher)
	}
	go func() {
		wg.Wait()
		close(done)
	}()
	return status
}

// Stop stops all watchers and waits for them to exit.
func (w *Watcher) Stop() {
	w.mu.Lock()
	cancel := w.cancel
	done := w.done
	w.cancel = nil
	w.done = nil
	w.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}
