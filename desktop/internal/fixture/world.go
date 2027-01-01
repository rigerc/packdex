package fixture

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"

	"github.com/rigerc/packdex/desktop/internal/engine"
)

// world makes a fake engine behave: what is added is in the pack afterwards, and
// what is removed is gone. It does no network and writes no pack file.
type world struct {
	engine *engine.Fake
	delay  time.Duration // how long a platform takes to answer
	fail   error         // what every platform answers instead

	mu      sync.Mutex
	packs   map[string]*Pack
	running map[string]bool // packs whose game runs
}

func newWorld(e *engine.Fake, packs []Pack) *world {
	w := &world{engine: e, packs: map[string]*Pack{}, running: map[string]bool{}}
	for i := range packs {
		p := packs[i]
		w.packs[p.Dir] = &p
		w.publish(&p)
	}
	return w
}

// publish tells the engine what the pack is like now. The caller holds mu, or is
// the only one that knows of the pack.
func (w *world) publish(p *Pack) {
	if p.Err != nil {
		w.engine.SetErr("overview:"+p.Dir, p.Err)
		w.engine.SetErr("list:"+p.Dir, p.Err)
		return
	}
	w.engine.SetOverview(p.Dir, p.Overview)
	w.engine.SetList(p.Dir, app.ListResult{Entries: slices.Clone(p.Entries)}, nil)
	for _, e := range p.Entries {
		why := app.WhyResult{Key: e.Key, Requested: !e.Dependency, Paths: [][]string{}}
		for _, by := range neededBy(p.Entries, e.Key) {
			why.Paths = append(why.Paths, []string{by, e.Key})
		}
		w.engine.SetWhy(p.Dir, e.Key, why, nil)
	}
}

// neededBy is the keys of the entries that need key.
func neededBy(entries []app.ListEntry, key string) []string {
	var out []string
	for _, p := range catalog() {
		if slices.Contains(p.needs, key) && slices.ContainsFunc(entries, func(e app.ListEntry) bool { return e.Key == p.slug }) {
			out = append(out, p.slug)
		}
	}
	return out
}

// wire makes the calls of the engine act on the packs.
func (w *world) wire() {
	e := w.engine
	e.SearchFn, e.AddFn, e.RemoveFn = w.search, w.add, w.remove
	e.UpdateFn, e.UpdateVersionsFn = w.update, w.updateVersions
	e.PinFn, e.PairFn = w.pin, w.pair
	e.EditEntryFn, e.EditPackFn = w.editEntry, w.editPack
	e.MinecraftFn = func(ctx context.Context) ([]string, error) {
		return []string{"1.21.4", "1.21.1", "1.20.1"}, w.platform(ctx)
	}
	e.LoaderFn = func(ctx context.Context, _, minecraft string) ([]string, error) {
		build := strings.TrimPrefix(minecraft, "1.")
		return []string{build + ".220", build + ".219"}, w.platform(ctx)
	}
	e.PlayFn, e.GameStatusFn, e.StopGameFn = w.play, w.gameStatus, w.stopGame
}

// platform is what asking Modrinth or CurseForge costs: the delay, and the
// failure when there is one.
func (w *world) platform(ctx context.Context) error {
	if err := wait(ctx, w.delay); err != nil {
		return err
	}
	return w.fail
}

func wait(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// change runs edit on a pack, and publishes the pack when edit succeeds.
func (w *world) change(dir string, edit func(*Pack) error) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	p, ok := w.packs[dir]
	if !ok {
		return &model.Error{Code: model.CodePackNotFound, Message: "no pack in " + dir}
	}
	if err := edit(p); err != nil {
		return err
	}
	w.publish(p)
	return nil
}

func entryIndex(entries []app.ListEntry, key string) int {
	return slices.IndexFunc(entries, func(e app.ListEntry) bool { return e.Key == key })
}

func notInPack(key string) error {
	return &model.Error{Code: model.CodeNotFound, Message: key + " is not in the pack", Hint: "Choose an entry of the list."}
}

func (w *world) search(ctx context.Context, _ string, o app.SearchOptions) (app.SearchResult, error) {
	if err := w.platform(ctx); err != nil {
		return app.SearchResult{}, err
	}
	var hits []app.SearchHit
	for _, p := range catalog() {
		if p.typ == o.Type && strings.Contains(strings.ToLower(p.name), strings.ToLower(o.Query)) {
			hits = append(hits, p.hit())
		}
	}
	from := min(o.Offset, len(hits))
	to := len(hits)
	if o.Limit > 0 {
		to = min(from+o.Limit, to)
	}
	return app.SearchResult{Hits: hits[from:to]}, nil
}

func (w *world) add(ctx context.Context, dir string, o app.AddOptions) (app.AddResult, []model.Warning, error) {
	if err := w.platform(ctx); err != nil {
		return app.AddResult{}, nil, err
	}
	out := app.AddResult{DryRun: o.DryRun}
	projects := catalog()
	err := w.change(dir, func(p *Pack) error {
		entries := slices.Clone(p.Entries)
		put := func(pr project, by string) {
			if entryIndex(entries, pr.slug) >= 0 {
				return
			}
			e := entryOf(pr)
			c := changeOf(e, app.ActionAdded, "", pr.version)
			if by != "" {
				e.Dependency, c.Dependency, c.NeededBy = true, true, []string{by}
			}
			entries, out.Changes = append(entries, e), append(out.Changes, c)
		}
		for _, ref := range o.Refs {
			pr, ok := find(projects, func(p project) bool { return ref == "mr:"+p.id() || ref == p.slug })
			if !ok {
				return &model.Error{Code: model.CodeNotFound, Message: "no project " + ref, Hint: "Search for it by name."}
			}
			put(pr, "")
			for _, slug := range pr.needs {
				if dep, ok := find(projects, func(p project) bool { return p.slug == slug }); ok {
					put(dep, pr.slug)
				}
			}
		}
		if !o.DryRun {
			p.Entries = entries
			p.count()
		}
		return nil
	})
	return out, nil, err
}

func changeOf(e app.ListEntry, action, from, to string) app.Change {
	return app.Change{
		Key: e.Key, Name: e.Name, Type: e.Type, Action: action, From: from, To: to,
		Source: e.Source, Pairing: e.Pairing, Dependency: e.Dependency, NeededBy: nil,
	}
}

func (w *world) remove(_ context.Context, dir string, keys []string) (app.RemoveResult, []model.Warning, error) {
	var out app.RemoveResult
	err := w.change(dir, func(p *Pack) error {
		entries := slices.Clone(p.Entries)
		drop := func(i int) {
			e := entries[i]
			out.Removed = append(out.Removed, e.Key)
			out.Changes = append(out.Changes, changeOf(e, app.ActionRemoved, e.Version, ""))
			entries = slices.Delete(entries, i, i+1)
		}
		for _, key := range keys {
			i := entryIndex(entries, key)
			if i < 0 {
				return notInPack(key)
			}
			drop(i)
		}
		// And the dependencies that nothing else needs.
		for i := len(entries) - 1; i >= 0; i-- {
			if entries[i].Dependency && len(neededBy(entries, entries[i].Key)) == 0 {
				drop(i)
			}
		}
		p.Entries = entries
		p.count()
		return nil
	})
	return out, nil, err
}

func (w *world) update(ctx context.Context, dir string, keys []string, check, _ bool) (app.UpdateResult, []model.Warning, error) {
	out := app.UpdateResult{Check: check}
	if err := w.platform(ctx); err != nil {
		return out, nil, err
	}
	projects := catalog()
	err := w.change(dir, func(p *Pack) error {
		for i := range p.Entries {
			e := &p.Entries[i]
			if len(keys) > 0 && !slices.Contains(keys, e.Key) {
				continue
			}
			pr, ok := find(projects, func(p project) bool { return p.slug == e.Key })
			if !ok || pr.newest == e.Version {
				continue
			}
			if e.Pin != "" {
				out.Skipped = append(out.Skipped, app.Skipped{Key: e.Key, Reason: "pinned to " + e.Pin})
				continue
			}
			out.Changes = append(out.Changes, changeOf(*e, app.ActionUpdated, e.Version, pr.newest))
			if !check {
				e.Version = pr.newest
			}
		}
		return nil
	})
	return out, nil, err
}

// updateVersions moves the pack, except that one entry has no file for another
// Minecraft version and is in the way until it is dropped.
func (w *world) updateVersions(ctx context.Context, q app.VersionsRequest) (app.VersionsResult, []model.Warning, error) {
	var out app.VersionsResult
	if err := w.platform(ctx); err != nil {
		return out, nil, err
	}
	const blocked = "supplementaries"
	err := w.change(q.WorkDir, func(p *Pack) error {
		ov := p.Overview
		minecraft, loader := ov.Minecraft, q.LoaderVersion
		if q.Minecraft != "" {
			minecraft = q.Minecraft
		}
		if loader == "" || loader == app.LatestLoader {
			loader = strings.TrimPrefix(minecraft, "1.") + ".220"
		}
		out.Check, out.LoaderName = q.Check, ov.Loader.Name
		out.Minecraft = app.VersionChange{From: ov.Minecraft, To: minecraft}
		out.Loader = app.VersionChange{From: ov.Loader.Version, To: loader}
		entries := slices.Clone(p.Entries)
		if i := entryIndex(entries, blocked); i >= 0 && minecraft != ov.Minecraft {
			if !q.DropMissing {
				out.Blocked = []app.Blocked{{Key: blocked, Kind: "no_version", Reason: "no file for Minecraft " + minecraft}}
				return &model.Error{Code: model.CodeNoVersion, Message: "1 entry has no file for Minecraft " + minecraft, Hint: "Drop it, or wait for a file.", Entries: []string{blocked}}
			}
			out.Dropped = []string{blocked}
			entries = slices.Delete(entries, i, i+1)
		}
		if !q.Check {
			p.Entries, p.Overview.Minecraft, p.Overview.Loader.Version = entries, minecraft, loader
			p.count()
		}
		return nil
	})
	return out, nil, err
}

func (w *world) pin(_ context.Context, dir, key, version string, remove bool) (app.PinResult, []model.Warning, error) {
	out := app.PinResult{Key: key}
	err := w.change(dir, func(p *Pack) error {
		i := entryIndex(p.Entries, key)
		if i < 0 {
			return notInPack(key)
		}
		e := &p.Entries[i]
		switch {
		case remove:
			e.Pin = ""
		case version != "":
			e.Pin, e.Version = version, version
		default:
			e.Pin = e.Version
		}
		out.Pin, out.Version = e.Pin, e.Version
		return nil
	})
	return out, nil, err
}

func (w *world) pair(ctx context.Context, dir, key, _ string) (app.PairResult, []model.Warning, error) {
	if err := w.platform(ctx); err != nil {
		return app.PairResult{}, nil, err
	}
	var out app.PairResult
	err := w.change(dir, func(p *Pack) error {
		i := entryIndex(p.Entries, key)
		if i < 0 {
			return notInPack(key)
		}
		p.Entries[i].Pairing = model.PairSHA1
		return nil
	})
	return out, nil, err
}

func (w *world) editEntry(_ context.Context, q app.EditEntryRequest) (app.EditEntryResult, []model.Warning, error) {
	out := app.EditEntryResult{Key: q.Key, Changed: true}
	err := w.change(q.WorkDir, func(p *Pack) error {
		i := entryIndex(p.Entries, q.Key)
		if i < 0 {
			return notInPack(q.Key)
		}
		e := &p.Entries[i]
		if q.Side != nil {
			e.Side = *q.Side
		}
		if q.Optional != nil {
			e.Optional = *q.Optional
		}
		if q.Channel != nil {
			e.Channel = *q.Channel
		}
		out.Side, out.Optional, out.Channel = e.Side, e.Optional, e.Channel
		return nil
	})
	return out, nil, err
}

func (w *world) editPack(q app.EditPackRequest) (app.EditPackResult, error) {
	out := app.EditPackResult{Changed: true}
	err := w.change(q.WorkDir, func(p *Pack) error {
		ov := &p.Overview
		if q.Name != nil {
			ov.Name = *q.Name
		}
		if q.Version != nil {
			ov.Version = *q.Version
		}
		if q.Summary != nil {
			ov.Summary = *q.Summary
		}
		out.Name, out.Version, out.Summary = ov.Name, ov.Version, ov.Summary
		return nil
	})
	return out, err
}

// play asks for the EULA as packdex's own launcher does, and then the game runs
// until it is stopped.
func (w *world) play(ctx context.Context, q app.PlayRequest) (app.PlayResult, []model.Warning, error) {
	if q.Progress != nil {
		q.Progress(app.Event{Message: "Checking the game files"})
	}
	if err := w.platform(ctx); err != nil {
		return app.PlayResult{}, nil, err
	}
	if q.Prepare {
		return app.PlayResult{Launcher: q.Launcher}, nil, nil
	}
	if q.Confirm != nil {
		ok, err := q.Confirm(ctx, "https://aka.ms/MinecraftEULA")
		if err != nil {
			return app.PlayResult{}, nil, err
		}
		if !ok {
			return app.PlayResult{}, nil, &model.Error{Code: model.CodeEULA, Message: "the Minecraft EULA is not accepted", Hint: "Accept it to play."}
		}
	}
	w.mu.Lock()
	w.running[q.WorkDir] = true
	w.mu.Unlock()
	return app.PlayResult{Launcher: q.Launcher, Started: true}, nil, nil
}

func (w *world) gameStatus(dir string) (app.GameStatusResult, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := app.GameStatusResult{Dir: dir}
	p, ok := w.packs[dir]
	switch {
	case w.running[dir]:
		out.Running, out.PID = true, 4242
	case ok && p.Game != nil:
		return *p.Game, nil
	}
	return out, nil
}

func (w *world) stopGame(_ context.Context, dir string) (bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	ran := w.running[dir]
	delete(w.running, dir)
	return ran, nil
}
