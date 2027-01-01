package game

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rigerc/packdex/internal/crash"
	"github.com/rigerc/packdex/internal/model"
)

const (
	defaultGrace = 30 * time.Second
	// killWait is how long the system may take to end a killed process.
	killWait = 10 * time.Second
	// lockWait is how long another process may hold the lock of the record.
	lockWait  = 5 * time.Second
	pollEvery = 50 * time.Millisecond

	tailLines = 40
	logScan   = 4 << 20 // bytes at the end of the log that are read
	lineLimit = 8 << 10 // bytes of a line that are looked at
)

// Game is a game that this process started. It goes on when this process ends.
type Game struct {
	dir     string
	pid     int
	process string
	before  crash.Reports

	done     chan struct{} // closed when the game ended and was waited for
	trimDone chan struct{} // closed after the log trimmer exits
	exit     int           // set before done is closed
	waitErr  error         // set before done is closed

	mu      sync.Mutex
	stopped bool
	result  *Result
}

// PID is the process ID of the game.
func (g *Game) PID() int { return g.pid }

// LogPath is where the game of a game folder writes its output.
func LogPath(dir string) string { return filepath.Join(dir, metaDir, logName) }

// Result is how a game ended.
type Result struct {
	ExitCode int // 128 plus the signal for a game that a signal ended
	Stopped  bool
	// CrashReport is the newest report since the start, relative to the game
	// folder, or "".
	CrashReport string
	Reasons     []string
	Tail        []string // the last lines of the log
}

// Start starts the game of the folder c.Dir, with its output in
// .packdex/game.log there. ctx only covers the start: ending it later does not
// end the game. A game that already runs in the folder is a conflict.
func Start(ctx context.Context, c Command) (*Game, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := supported(); err != nil {
		return nil, err
	}
	if !filepath.IsAbs(c.Dir) {
		return nil, ioFailed(nil, "the game folder is not an absolute path")
	}
	meta := filepath.Join(c.Dir, metaDir)
	if err := makeDir(meta); err != nil {
		return nil, err
	}
	var g *Game
	// Waited for, since a game that just ended holds it while its record goes.
	err := withRecordLock(ctx, c.Dir, func() error {
		if _, ok, err := running(c.Dir); err != nil || ok {
			if ok {
				return conflict(c.Dir)
			}
			return err
		}
		if err := makeDir(filepath.Join(meta, nativesDir)); err != nil {
			return err
		}
		var err error
		g, err = launch(c)
		return err
	})
	if err != nil {
		return nil, err
	}
	return g, nil
}

// launch starts the process and writes the record; the lock is held.
func launch(c Command) (*Game, error) {
	log, err := newLog(filepath.Join(c.Dir, metaDir, logName))
	if err != nil {
		return nil, err
	}
	// The game has its own handle.
	defer func() { _ = log.Close() }()

	before := crash.List(c.Dir)
	cmd := exec.Command(c.Path, c.Args...) // #nosec G204 -- the chosen Java, without a shell
	cmd.Dir = c.Dir
	// A nil environment would mean to inherit everything.
	cmd.Env = append([]string{}, c.Env...)
	cmd.Stdout, cmd.Stderr = log, log
	detach(cmd)
	started := time.Now()
	if err := cmd.Start(); err != nil {
		return nil, startFailed(err)
	}

	g := &Game{
		dir: c.Dir, pid: cmd.Process.Pid, process: "", before: before,
		done: make(chan struct{}), trimDone: make(chan struct{}), exit: 0, waitErr: nil,
		mu: sync.Mutex{}, stopped: false, result: nil,
	}
	// Until it is waited for, even a game that ended at once can be identified.
	identity, ok, err := processIdentity(g.pid)
	if err == nil && !ok {
		identity = "ended"
	}
	if err == nil {
		g.process = identity
		err = writeRecord(c.Dir, record{
			Format: recordFormat, PID: g.pid, Process: identity, Started: started.UTC(), Log: logName, Stopped: false,
			Ended: time.Time{}, Exited: false, ExitCode: 0,
		})
	}
	if err != nil {
		// Without a record nobody could find it again.
		_ = killGroup(g.pid)
		_ = cmd.Wait()
		return nil, startFailed(err)
	}
	go func() {
		defer close(g.trimDone)
		limitLog(LogPath(c.Dir), logLimit, logKeep, logCheckEvery, g.done)
	}()
	go func() {
		err := cmd.Wait()
		var exit *exec.ExitError
		if err != nil && !errors.As(err, &exit) {
			g.waitErr = err
		} else {
			g.exit = exitCode(cmd.ProcessState)
		}
		close(g.done)
		// Nobody waits for a detached game, but its end is noted all the same.
		_, _ = g.Wait(context.Background())
	}()
	return g, nil
}

// newLog makes an empty log. Whatever had the name is removed first, so that a
// link there is not followed.
func newLog(path string) (*os.File, error) {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, ioFailed(err, "cannot remove the old "+path)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|os.O_APPEND, fileMode) //nolint:gosec // in the game folder
	if err != nil {
		return nil, ioFailed(err, "cannot create "+path)
	}
	return f, nil
}

// Wait returns when the game has ended. When ctx ends first it returns
// ctx.Err() and leaves the game running.
func (g *Game) Wait(ctx context.Context) (Result, error) {
	none := Result{ExitCode: 0, Stopped: false, CrashReport: "", Reasons: nil, Tail: nil}
	select {
	case <-g.done:
	default:
		select {
		case <-g.done:
		case <-ctx.Done():
			return none, ctx.Err()
		}
	}
	if g.trimDone != nil {
		<-g.trimDone
	}
	if g.waitErr != nil {
		return none, ioFailed(g.waitErr, "cannot wait for the game")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.result == nil {
		result := g.read()
		result.Stopped = g.noteEnd()
		if !result.Stopped && result.ExitCode != 0 && result.CrashReport == "" {
			result.Reasons = LoaderReasons(g.dir)
		}
		g.result = &result
	}
	result := *g.result
	result.Reasons, result.Tail = slices.Clone(result.Reasons), slices.Clone(result.Tail)
	return result, nil
}

// read collects what the game left behind.
func (g *Game) read() Result {
	result := Result{ExitCode: g.exit, Stopped: false, CrashReport: crash.Newest(g.dir, g.before), Reasons: nil, Tail: nil}
	if result.CrashReport != "" {
		result.Reasons = crash.Reasons(crash.Read(g.dir, result.CrashReport))
	}
	lines := logLines(g.dir)
	result.Tail = slices.Clone(lines[max(0, len(lines)-tailLines):])
	return result
}

// LoaderReasons is why Fabric Loader refused to start the last game of a game
// folder; it writes no report.
func LoaderReasons(dir string) []string {
	var reader crash.FailureReader
	for _, line := range logLines(dir) {
		reader.Read(line)
	}
	return reader.Reasons()
}

// logLines are the lines at the end of the log, safe to print, without empty
// ones.
func logLines(dir string) []string {
	path := filepath.Join(dir, metaDir, logName)
	// The game could have put something else there.
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		return nil
	}
	f, err := os.Open(path) //nolint:gosec // a regular file of the game folder
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil
	}
	skip := max(0, info.Size()-logScan)
	data, err := io.ReadAll(io.NewSectionReader(f, skip, logScan))
	if err != nil {
		return nil
	}
	text := string(data)
	if skip > 0 {
		_, text, _ = strings.Cut(text, "\n") // the first line is cut off
	}
	var lines []string
	for line := range strings.Lines(text) {
		if clean := crash.CleanText(line[:min(len(line), lineLimit)]); clean != "" {
			lines = append(lines, clean)
		}
	}
	return lines
}

// noteEnd writes into the record how the game ended, if it is still this game's,
// and tells whether someone had asked it to stop. The caller holds g.mu. A record
// that cannot be written is harmless: its process is gone.
func (g *Game) noteEnd() (stopped bool) {
	stopped = g.stopped
	_ = withRecordLock(context.Background(), g.dir, func() error {
		r, err := readRecord(g.dir)
		if err != nil || r.PID != g.pid || r.Process != g.process {
			return err
		}
		stopped = stopped || r.Stopped
		if !r.Ended.IsZero() {
			return nil // StopRunning was first
		}
		r.Stopped, r.Ended = stopped, time.Now().UTC()
		r.Exited, r.ExitCode = true, g.exit
		return writeRecord(g.dir, r)
	})
	return stopped
}

// withRecordLock runs do while no other process reads and then changes the
// record. .packdex must exist.
func withRecordLock(ctx context.Context, dir string, do func() error) error {
	lock, err := lockFile(dir)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, lockWait)
	defer cancel()
	if _, err := lock.TryLockContext(ctx, pollEvery); err != nil {
		return &model.Error{
			Code: model.CodeConflict, Message: "another packdex is starting or stopping the game in " + dir,
			Hint: "Try again", Entries: nil, Err: err,
		}
	}
	defer func() { _ = lock.Close() }()
	return do()
}

// Stop asks the game to end, and kills it when it has not ended after grace; 0
// means 30 seconds. It returns when the game is gone and its end is noted.
func (g *Game) Stop(grace time.Duration) error {
	select {
	case <-g.done:
		return nil
	default:
	}
	g.mu.Lock()
	g.stopped = true
	g.mu.Unlock()
	err := end(g.pid, grace, func() (bool, error) {
		select {
		case <-g.done:
			return true, nil
		default:
			return false, nil
		}
	})
	if err == nil {
		_, err = g.Wait(context.Background())
	}
	return err
}

// StopRunning ends the game of a game folder as Stop does, for a game that
// another process started. Nothing running is not an error.
func StopRunning(dir string, grace time.Duration) error {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return ioFailed(err, "cannot resolve "+dir)
	}
	r, ok, err := running(dir)
	if err != nil || !ok {
		return err
	}
	// Tells whoever waits for the game that it did not just end. The game is
	// stopped even if this cannot be written.
	_ = withRecordLock(context.Background(), dir, func() error {
		now, err := readRecord(dir)
		if err != nil || now != r {
			return err
		}
		now.Stopped = true
		return writeRecord(dir, now)
	})
	if err := end(r.PID, grace, func() (bool, error) {
		identity, ok, err := processIdentity(r.PID)
		return !ok || identity != r.Process, err
	}); err != nil {
		return err
	}
	// The packdex that started it may be gone, so the end is noted here too.
	_ = withRecordLock(context.Background(), dir, func() error {
		now, err := readRecord(dir)
		if err != nil || now.PID != r.PID || now.Process != r.Process || !now.Ended.IsZero() {
			return err
		}
		now.Stopped, now.Ended = true, time.Now().UTC()
		return writeRecord(dir, now)
	})
	return nil
}

// end signals the process group of the game until gone says that it ended.
func end(group int, grace time.Duration, gone func() (bool, error)) error {
	if grace <= 0 {
		grace = defaultGrace
	}
	for _, step := range []struct {
		signal func(int) error
		wait   time.Duration
	}{{terminateGroup, grace}, {killGroup, killWait}} {
		// Looked at before each signal: the ID of a game that is gone can be reused.
		if done, err := gone(); err != nil || done {
			return wrapStop(err)
		}
		if err := step.signal(group); err != nil {
			return wrapStop(err)
		}
		deadline := time.Now().Add(step.wait)
		for time.Now().Before(deadline) {
			if done, err := gone(); err != nil || done {
				return wrapStop(err)
			}
			time.Sleep(pollEvery)
		}
	}
	return ioFailed(nil, "the game does not end")
}

func wrapStop(err error) error {
	if err == nil {
		return nil
	}
	return ioFailed(err, "cannot stop the game")
}

func conflict(dir string) error {
	return &model.Error{
		Code: model.CodeConflict, Message: "the game already runs in " + dir, Hint: "Stop it, or wait for it to end",
		Entries: nil, Err: nil,
	}
}

func startFailed(err error) error {
	return &model.Error{
		Code: model.CodeInternal, Message: "cannot start the game", Hint: "Check the Java installation and the game folder",
		Entries: nil, Err: err,
	}
}
