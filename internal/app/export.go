package app

import (
	"context"

	"github.com/rigerc/packdex/internal/pkgio"
)

// ExportRequest selects an export.
type ExportRequest struct {
	WorkDir  string
	Target   pkgio.Target
	Check    bool
	Strict   bool
	Progress Progress
}

// Export builds a pack for a platform or a server. The report is filled even
// when entries are blocked.
func (d *Deps) Export(ctx context.Context, q ExportRequest) (pkgio.Report, error) {
	none := pkgio.Report{Target: q.Target, Output: "", Bundled: []pkgio.Bundled{}, Blocked: nil, Warnings: nil}
	p, err := openFrom(q.WorkDir)
	if err != nil {
		return none, err
	}
	if err := p.CheckLock(); err != nil {
		return none, err
	}
	return pkgio.Export(ctx, pkgio.ExportOptions{
		Manifest: p.Manifest, Lock: p.Lock, PackDir: p.Dir,
		Fetcher: reportingFetcher{inner: d.Fetcher(p.Dir), progress: q.Progress},
		Target:  q.Target, OutDir: "", Strict: q.Strict, Check: q.Check,
	})
}
