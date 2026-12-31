package app

import (
	"context"

	"github.com/rigerc/packdex/internal/install"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/model"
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
	none := pkgio.Report{Target: q.Target, Output: "", Bundled: []pkgio.Bundled{}, Blocked: nil, Warnings: nil, NeedsKey: nil, Manual: nil}
	p, err := d.openFrom(q.WorkDir)
	if err != nil {
		return none, err
	}
	if !q.Check {
		if err := install.RefuseLinks(p.Dir, "dist"); err != nil {
			return none, err
		}
	}
	if err := p.CheckLock(); err != nil {
		return none, err
	}
	opts := pkgio.ExportOptions{
		Manifest: p.Manifest, Lock: p.Lock, PackDir: p.Dir,
		Fetcher: reportingFetcher{inner: d.Fetcher(p.Dir), progress: q.Progress},
		Target:  q.Target, OutDir: "", Strict: q.Strict, Check: q.Check, ClientMemory: 0,
	}
	if q.Target == pkgio.TargetCurseForge {
		if opts.ClientMemory, err = d.exportMemory(p); err != nil {
			return none, err
		}
	}
	opts.Lock = d.withLicenses(ctx, opts)
	return pkgio.Export(ctx, opts)
}

// exportMemory is the memory in MiB to recommend to players: what the pack sets,
// else the estimate. This computer and its local.toml have no say in it.
func (d *Deps) exportMemory(p *Pack) (int, error) {
	set := p.Manifest.Java.Client
	if set.Memory != 0 {
		return set.Memory, nil
	}
	need, err := d.memoryNeed(p, model.SideClient)
	return max(need.needed, set.MinMemory), err
}

// withLicenses returns the lock with the missing licenses of the files to be
// bundled filled in from the catalog, which is ModDex and, without it, the
// platforms. The lock file is not changed. A license that cannot be found stays
// unknown, so this never fails.
func (d *Deps) withLicenses(ctx context.Context, o pkgio.ExportOptions) *lock.Lock {
	// A check names what would be bundled; its errors are the export's to report.
	o.Check = true
	plan, _ := pkgio.Export(ctx, o)
	found := copyEntries(o.Lock)
	for _, b := range plan.Bundled {
		e := found.Entries[b.Key]
		if e.License != "" || e.Source.Counterpart() == "" {
			continue
		}
		info, err := d.Catalog.Info(ctx, identityOf(b.Key, e))
		if platformDown(err) || ctx.Err() != nil {
			// Asking again for every other entry would only add waiting.
			break
		}
		if err != nil {
			continue
		}
		e.License = info.License
		found.Entries[b.Key] = e
	}
	return found
}
