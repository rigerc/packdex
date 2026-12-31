package catalog

import (
	"sync"
	"time"
)

// Wait holds until when the primary takes no requests. The Autos that share one
// ask it with the same token. The zero value is no wait; it is safe for
// concurrent use.
type Wait struct {
	mu    sync.Mutex
	until time.Time
}

// extend makes the wait last at least until then.
func (w *Wait) extend(until time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if until.After(w.until) {
		w.until = until
	}
}

func (w *Wait) pending(now time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return now.Before(w.until)
}
