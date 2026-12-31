package app

import (
	"context"
	"fmt"

	"github.com/rigerc/packdex/internal/fetch"
	"github.com/rigerc/packdex/internal/model"
)

// Stage is the part of a long command that an Event belongs to.
type Stage string

// The stages of the long commands.
const (
	StageRead     Stage = "read"     // reading a pack of another format
	StageUnpack   Stage = "unpack"   // unpacking a packdex archive
	StageGit      Stage = "git"      // fetching a pack with Git
	StageResolve  Stage = "resolve"  // choosing versions for changed entries
	StageLookup   Stage = "lookup"   // asking the platforms about projects
	StageDownload Stage = "download" // fetching files
	StageLoader   Stage = "loader"   // preparing the mod loader
	StageStart    Stage = "start"    // starting the server
	StageGame     Stage = "game"     // getting the game and its loader for packdex's launcher
	StageLaunch   Stage = "launch"   // starting the game
)

// Event is one step of a long command. It either has a Message, or it only
// updates the numbers of a download.
type Event struct {
	Stage Stage
	// Message is the line for people; it is empty for a pure number update.
	Message string
	// Done and Total count the files of one batch of downloads. A command can
	// fetch several batches, one after the other.
	Done, Total int
	// Bytes and TotalBytes are those of the same batch. TotalBytes is 0 when
	// the size of any file is unknown.
	Bytes, TotalBytes int64
}

// Progress receives what a long command is doing. The calls of one operation
// come one at a time, though not always on the same goroutine, and none comes
// after the operation returned. nil discards everything.
type Progress func(Event)

func (p Progress) say(stage Stage, format string, a ...any) {
	if p != nil {
		p(Event{Stage: stage, Message: fmt.Sprintf(format, a...), Done: 0, Total: 0, Bytes: 0, TotalBytes: 0})
	}
}

// downloads passes the numbers of a download on, or is nil when nobody listens.
func (p Progress) downloads() func(fetch.Progress) {
	if p == nil {
		return nil
	}
	return func(n fetch.Progress) {
		p(Event{Stage: StageDownload, Message: "", Done: n.Done, Total: n.Total, Bytes: n.Bytes, TotalBytes: n.TotalBytes})
	}
}

// downloader is what reportingFetcher needs from a fetcher.
type downloader interface {
	FetchAllProgress(ctx context.Context, files map[string]model.FileRef, report func(fetch.Progress)) (map[string]fetch.Result, error)
}

// reportingFetcher is a fetcher for install, import, export and site that says
// what it downloads.
type reportingFetcher struct {
	inner    downloader
	progress Progress
}

func (f reportingFetcher) FetchAll(ctx context.Context, files map[string]model.FileRef) (map[string]fetch.Result, error) {
	var report func(fetch.Progress)
	if len(files) > 0 {
		f.progress.say(StageDownload, "fetching %d files", len(files))
		report = f.progress.downloads()
	}
	return f.inner.FetchAllProgress(ctx, files, report)
}
