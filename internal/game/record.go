package game

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"

	"github.com/rigerc/packdex/internal/model"
)

// Names inside a game folder's .packdex directory. The lock is not the install
// lock: installing holds that one for as long as it runs.
const (
	logName    = "game.log"
	recordName = "game.json"
	lockName   = "game.lock"

	recordFormat = 1
	recordLimit  = 64 << 10
	dirMode      = 0o750
	fileMode     = 0o600
)

// record says which process is the game of a folder.
type record struct {
	Format int `json:"format"`
	PID    int `json:"pid"`
	// Process tells this process from a later one with the same ID.
	Process string    `json:"process"`
	Started time.Time `json:"started"`
	// Log is the name of the log in .packdex.
	Log string `json:"log"`
	// Stopped is set when someone asked the game to end.
	Stopped bool `json:"stopped,omitempty"`
	// Ended is set once the game is known to have ended. The record stays, to say
	// how the last game went.
	Ended time.Time `json:"ended,omitzero"`
	// ExitCode is set, with Exited, when packdex still ran and saw the game end.
	Exited   bool `json:"exited,omitempty"`
	ExitCode int  `json:"exit_code,omitempty"`
}

var noRecord = record{
	Format: 0, PID: 0, Process: "", Started: time.Time{}, Log: "", Stopped: false,
	Ended: time.Time{}, Exited: false, ExitCode: 0,
}

// Status is what the record of a game folder says.
type Status struct {
	Running bool
	PID     int
	Started time.Time
	Log     string
	// Last is the game that ended last, or nil when none is known or one runs.
	Last *Ending
}

// Ending is what is known of a game that ended.
type Ending struct {
	Started time.Time
	Ended   time.Time // zero when packdex did not run then
	Stopped bool      // someone asked it to end
	// Exited is true when ExitCode is known.
	Exited   bool
	ExitCode int
}

// Failed reports whether the game ended badly by itself, as far as is known.
func (e Ending) Failed() bool { return e.Exited && !e.Stopped && e.ExitCode != 0 }

var notRunning = Status{Running: false, PID: 0, Started: time.Time{}, Log: "", Last: nil}

// StatusOf tells whether the game of this game folder runs. A missing or damaged
// record, and one of a process that is gone, mean that it does not.
func StatusOf(dir string) (Status, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return notRunning, ioFailed(err, "cannot resolve "+dir)
	}
	r, ok, err := running(dir)
	if err != nil {
		return notRunning, err
	}
	if ok {
		return Status{Running: true, PID: r.PID, Started: r.Started, Log: LogPath(dir), Last: nil}, nil
	}
	status := notRunning
	if r != noRecord {
		status.Last = &Ending{Started: r.Started, Ended: r.Ended, Stopped: r.Stopped, Exited: r.Exited, ExitCode: r.ExitCode}
	}
	return status, nil
}

// running reads the record and checks that its process is still the game. The
// record of a game that ended is returned with false.
func running(dir string) (record, bool, error) {
	r, err := readRecord(dir)
	if err != nil || r == noRecord || !r.Ended.IsZero() {
		return r, false, err
	}
	identity, ok, err := processIdentity(r.PID)
	if err != nil {
		return noRecord, false, ioFailed(err, "cannot inspect the process of the game")
	}
	return r, ok && identity == r.Process, nil
}

// readRecord returns noRecord when there is none that can be used. Nothing in it
// is trusted: a cloned pack can bring any file.
func readRecord(dir string) (record, error) {
	meta := filepath.Join(dir, metaDir)
	path := filepath.Join(meta, recordName)
	for _, c := range []struct {
		path string
		dir  bool
	}{{meta, true}, {path, false}} {
		info, err := os.Lstat(c.path)
		if errors.Is(err, fs.ErrNotExist) || err == nil && (info.IsDir() != c.dir || !c.dir && !info.Mode().IsRegular()) {
			return noRecord, nil
		}
		if err != nil {
			return noRecord, ioFailed(err, "cannot inspect "+c.path)
		}
	}
	f, err := os.Open(path) //nolint:gosec // a regular file of the game folder
	if errors.Is(err, fs.ErrNotExist) {
		return noRecord, nil
	}
	if err != nil {
		return noRecord, ioFailed(err, "cannot open "+path)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, recordLimit))
	if err != nil {
		return noRecord, ioFailed(err, "cannot read "+path)
	}
	r := noRecord
	// A process ID below 2 would make a signal reach far more than one game.
	if json.Unmarshal(data, &r) != nil || r.Format != recordFormat || r.PID < 2 || r.Process == "" {
		return noRecord, nil
	}
	return r, nil
}

// writeRecord replaces the record as a whole.
func writeRecord(dir string, r record) (err error) {
	meta := filepath.Join(dir, metaDir)
	data, err := json.Marshal(r)
	if err != nil {
		return ioFailed(err, "cannot encode the record of the game")
	}
	temp, err := os.CreateTemp(meta, recordName+".*.tmp")
	if err != nil {
		return ioFailed(err, "cannot write in "+meta)
	}
	defer func() {
		if err != nil {
			_ = os.Remove(temp.Name())
		}
	}()
	_, writeErr := temp.Write(data)
	if err := errors.Join(writeErr, temp.Close()); err != nil {
		return ioFailed(err, "cannot write "+temp.Name())
	}
	if err := os.Rename(temp.Name(), filepath.Join(meta, recordName)); err != nil {
		return ioFailed(err, "cannot write the record of the game")
	}
	return nil
}

// makeDir creates a folder that packdex writes into, and refuses a link in its
// place: it could point at the user's own data.
func makeDir(path string) error {
	if err := os.Mkdir(path, dirMode); err != nil && !errors.Is(err, fs.ErrExist) {
		return ioFailed(err, "cannot create "+path)
	}
	info, err := os.Lstat(path)
	if err != nil {
		return ioFailed(err, "cannot inspect "+path)
	}
	if !info.IsDir() {
		return &model.Error{
			Code: model.CodeUnsafePath, Message: path + " is not a folder", Hint: "Replace it with a normal folder", Entries: nil, Err: nil,
		}
	}
	return nil
}

// lockFile is the lock of the record in a game folder whose .packdex exists.
func lockFile(dir string) (*flock.Flock, error) {
	path := filepath.Join(dir, metaDir, lockName)
	info, err := os.Lstat(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, ioFailed(err, "cannot inspect "+path)
	}
	if err == nil && !info.Mode().IsRegular() {
		return nil, &model.Error{
			Code: model.CodeUnsafePath, Message: path + " is not a file", Hint: "Remove it", Entries: nil, Err: nil,
		}
	}
	return flock.New(path), nil
}

func ioFailed(err error, message string) error {
	return &model.Error{Code: model.CodeInternal, Message: message, Hint: "", Entries: nil, Err: err}
}
