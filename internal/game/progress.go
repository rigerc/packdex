package game

import (
	"sync"
	"time"
)

// prepareReportEvery is the least time between two reports while files are read.
const prepareReportEvery = 100 * time.Millisecond

// PrepareStage says what Prepare is doing.
type PrepareStage string

// The stages, in their order. A version that is already prepared has none.
const (
	PrepareWait      PrepareStage = "wait"      // for another Prepare in the same folder
	PrepareData      PrepareStage = "data"      // reading Mojang's data
	PrepareJava      PrepareStage = "java"      // looking for Java
	PrepareLibraries PrepareStage = "libraries" // the client, its libraries, the asset index
	PrepareAssets    PrepareStage = "assets"    // textures, sounds and languages
	PrepareLoader    PrepareStage = "loader"    // the loader's installer
)

// PrepareProgress says how far Prepare is. The numbers are zero in stages
// without downloads of packdex.
type PrepareProgress struct {
	Stage       PrepareStage
	Done, Total int // files of the stage that are there, and files of the stage
	// Bytes counts the files that are there and the part read so far of the
	// others. A retry does not count a byte twice.
	Bytes      int64
	TotalBytes int64
}

// prepareReporter collects the numbers and calls the receiver, one call at a
// time.
type prepareReporter struct {
	report func(PrepareProgress)

	mu    sync.Mutex // guards the fields below and the calls of report
	state PrepareProgress
	last  time.Time
}

func newPrepareReporter(report func(PrepareProgress)) *prepareReporter {
	return &prepareReporter{report: report, mu: sync.Mutex{}, state: emptyProgress(""), last: time.Time{}}
}

func emptyProgress(stage PrepareStage) PrepareProgress {
	return PrepareProgress{Stage: stage, Done: 0, Total: 0, Bytes: 0, TotalBytes: 0}
}

// stage starts a stage without downloads.
func (r *prepareReporter) stage(stage PrepareStage) { r.start(stage, 0, 0) }

func (r *prepareReporter) start(stage PrepareStage, files int, size int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.state = emptyProgress(stage)
	r.state.Total, r.state.TotalBytes = files, size
	r.send()
}

func (r *prepareReporter) read(n int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.state.Bytes += n
	if time.Since(r.last) >= prepareReportEvery {
		r.send()
	}
}

// done counts one file and the bytes of it that were not counted while reading.
func (r *prepareReporter) done(rest int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.state.Done++
	r.state.Bytes += rest
	if r.state.Done == r.state.Total || time.Since(r.last) >= prepareReportEvery {
		r.send()
	}
}

// send calls the receiver. The caller holds mu.
func (r *prepareReporter) send() {
	r.last = time.Now()
	if r.report != nil {
		r.report(r.state)
	}
}
