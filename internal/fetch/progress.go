package fetch

import (
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/rigerc/packdex/internal/model"
)

// reportEvery is the least time between two reports while files are read.
const reportEvery = 100 * time.Millisecond

// Progress says how far one FetchAllProgress call is.
type Progress struct {
	Done, Total int // files fetched successfully, and files asked for
	// Bytes counts the fetched files, also those from the cache, and the part
	// read so far of the others. A retry does not count a byte twice.
	Bytes int64
	// TotalBytes is the sum of the recorded sizes, or 0 when any is unknown.
	TotalBytes int64
}

// tracker collects the numbers of one batch and hands them to the receiver on
// its own goroutine, so that a slow receiver never holds up a download. A nil
// tracker does nothing.
type tracker struct {
	report func(Progress)
	now    func() time.Time
	sizes  []int64       // recorded size of each file, 0 when unknown
	wake   chan struct{} // holds one signal that the queue or closed changed
	done   chan struct{} // closed when the last report has returned

	mu     sync.Mutex // guards the fields below
	state  Progress
	read   []int64 // bytes counted for each file
	last   time.Time
	queue  []Progress
	closed bool
}

// newTracker reports the start of a batch. The files are numbered in the order
// of their keys. Without a receiver there is no tracker.
func (f *Fetcher) newTracker(report func(Progress), files map[string]model.FileRef) *tracker {
	if report == nil {
		return nil
	}
	t := &tracker{
		report: report, now: f.now, sizes: make([]int64, 0, len(files)),
		wake: make(chan struct{}, 1), done: make(chan struct{}),
		mu: sync.Mutex{}, state: Progress{Done: 0, Total: len(files), Bytes: 0, TotalBytes: 0},
		read: make([]int64, len(files)), last: time.Time{}, queue: nil, closed: false,
	}
	known := true
	for _, key := range slices.Sorted(maps.Keys(files)) {
		size := max(files[key].Size, 0)
		t.sizes = append(t.sizes, size)
		t.state.TotalBytes += size
		known = known && size > 0
	}
	if !known {
		t.state.TotalBytes = 0
	}
	go t.deliver()
	t.mu.Lock()
	defer t.mu.Unlock()
	t.push(t.now())
	return t
}

// reader returns what to call with the bytes read so far in one attempt at
// file i, or nil when nobody listens.
func (t *tracker) reader(i int) func(int64) {
	if t == nil {
		return nil
	}
	return func(n int64) {
		t.mu.Lock()
		defer t.mu.Unlock()
		// A body that is too long is rejected; do not count beyond the record.
		if t.sizes[i] > 0 {
			n = min(n, t.sizes[i])
		}
		// Another attempt starts at zero and adds only what goes further.
		if n <= t.read[i] {
			return
		}
		t.state.Bytes += n - t.read[i]
		t.read[i] = n
		if now := t.now(); now.Sub(t.last) >= reportEvery {
			t.push(now)
		}
	}
}

// finished reports that file i was fetched and has this size.
func (t *tracker) finished(i int, size int64) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.state.Bytes += size - t.read[i]
	t.read[i] = size
	t.state.Done++
	t.push(t.now())
}

// push queues the current numbers. The caller holds mu.
func (t *tracker) push(now time.Time) {
	t.last = now
	t.queue = append(t.queue, t.state)
	t.signal()
}

func (t *tracker) signal() {
	select {
	case t.wake <- struct{}{}:
	default: // a signal is already waiting
	}
}

func (t *tracker) deliver() {
	defer close(t.done)
	for range t.wake {
		t.mu.Lock()
		queue, closed := t.queue, t.closed
		t.queue = nil
		t.mu.Unlock()
		for _, p := range queue {
			t.report(p)
		}
		if closed {
			return
		}
	}
}

// close waits until everything queued was reported.
func (t *tracker) close() {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.closed = true
	t.mu.Unlock()
	t.signal()
	<-t.done
}
