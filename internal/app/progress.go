package app

import (
	"context"
	"fmt"

	"github.com/rigerc/packdex/internal/fetch"
	"github.com/rigerc/packdex/internal/model"
)

// Progress receives what a long command is doing. nil discards it.
type Progress func(message string)

func (p Progress) say(format string, a ...any) {
	if p != nil {
		p(fmt.Sprintf(format, a...))
	}
}

// downloader is what install, import and export need from a fetcher.
type downloader interface {
	FetchAll(ctx context.Context, files map[string]model.FileRef) (map[string]fetch.Result, error)
}

type reportingFetcher struct {
	inner    downloader
	progress Progress
}

func (f reportingFetcher) FetchAll(ctx context.Context, files map[string]model.FileRef) (map[string]fetch.Result, error) {
	if len(files) > 0 {
		f.progress.say("fetching %d files", len(files))
	}
	return f.inner.FetchAll(ctx, files)
}
