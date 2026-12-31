package game

import (
	"fmt"
	"io"
	"os"
	"time"
)

const (
	// logLimit is how large the log may grow while packdex runs. A game that
	// repeats itself can write gigabytes in a minute.
	logLimit = 64 << 20
	// logKeep is how much of the start stays, where the cause mostly is.
	logKeep = 8 << 20
	// logEnd is how much of the end stays too.
	logEnd        = 1 << 20
	logCheckEvery = time.Second
)

// limitLog cuts the log each time it passes limit, until done is closed: the
// first keep bytes and the last logEnd bytes stay. The game
// writes to the file itself, not through packdex, so that it goes on when packdex
// ends; after that nothing limits the log.
func limitLog(path string, limit, keep int64, every time.Duration, done <-chan struct{}) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case <-ticker.C:
			cutLog(path, limit, keep)
		}
	}
}

func cutLog(path string, limit, keep int64) {
	// The game could have put something else there.
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= limit {
		return
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_APPEND, 0) //nolint:gosec // a regular file of the game folder
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	if opened, err := f.Stat(); err != nil || !os.SameFile(info, opened) {
		return
	}
	end, err := io.ReadAll(io.NewSectionReader(f, max(keep, info.Size()-logEnd), logEnd))
	if err != nil {
		return
	}
	// The game appends too, so what it writes next follows this.
	if f.Truncate(keep) == nil {
		note := fmt.Sprintf("\n[packdex] the log passed %d MB, so a part is left out here\n", limit>>20)
		_, _ = f.Write(append([]byte(note), end...))
	}
}
