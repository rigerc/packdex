package install

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/gofrs/flock"

	"github.com/rigerc/packdex/internal/model"
)

// Names inside a game folder's .packdex directory.
const (
	metaDir         = ".packdex"
	stateName       = "state.json"
	transactionName = "transaction.json"
	stagingName     = "staging"
	backupName      = "backup"
	sourceName      = "source"
	lockName        = "lock"
)

// Lock is the exclusive hold on one game folder.
type Lock struct {
	game string
	file *flock.Flock
}

// Acquire creates <game>/.packdex if needed and locks it. Call Close when done.
func Acquire(gameDir string) (*Lock, error) {
	game, err := filepath.Abs(gameDir)
	if err != nil {
		return nil, ioFail(err, "cannot resolve %s", gameDir)
	}
	meta := filepath.Join(game, metaDir)
	if err := os.MkdirAll(meta, dirMode); err != nil {
		return nil, ioFail(err, "cannot create %s", meta)
	}
	if err := checkMeta(game); err != nil {
		return nil, err
	}
	path := filepath.Join(meta, lockName)
	// The system drops the lock when a process dies, so a file left behind
	// never blocks.
	file := flock.New(path)
	locked, err := file.TryLock()
	if err != nil {
		return nil, ioFail(err, "cannot lock %s", path)
	}
	if !locked {
		return nil, fail(model.CodeConflict, "Wait for it to finish", nil, "another packdex is working in %s", game)
	}
	return &Lock{game: game, file: file}, nil
}

// Close releases the lock. The file stays: removing it would race other runs.
func (l *Lock) Close() error { return l.file.Close() }

// checkMeta refuses links where packdex moves and deletes files: they could
// point at the user's own data.
func checkMeta(game string) error {
	meta := filepath.Join(game, metaDir)
	for _, dir := range []string{
		meta, filepath.Join(meta, stagingName), filepath.Join(meta, backupName), filepath.Join(meta, sourceName),
	} {
		info, err := os.Lstat(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return ioFail(err, "cannot inspect %s", dir)
		}
		if !info.IsDir() {
			return fail(model.CodeUnsafePath, "Replace it with a normal folder", nil, "%s is not a folder", dir)
		}
	}
	return nil
}
