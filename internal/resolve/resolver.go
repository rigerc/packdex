package resolve

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

const defaultConcurrency = 8

// Resolver turns manifest changes into a new lock. Its platforms, catalog and
// callbacks must be safe for concurrent use.
type Resolver struct {
	// Platforms without CurseForge means there is no API key.
	Platforms map[model.Source]platform.Platform
	Catalog   Finder       // may be nil
	GitHub    GitHubPicker // needed for github entries
	// Fetch downloads and hashes a file and reads its mod IDs. It is required
	// for CurseForge, github, url and local entries. key names the entry, or
	// the project slug for a dependency that has no key yet.
	Fetch       func(ctx context.Context, key string, f model.FileRef) (Download, error)
	Concurrency int  // default 8
	Force       bool // accept declared incompatibilities
	// Leave names manifest keys that stay out of the lock for now, which leaves
	// it stale.
	Leave []string
}

// Result is a resolved lock and what the user should know about it.
type Result struct {
	Lock     *lock.Lock
	Warnings []model.Warning
	Removed  []string // keys of the old lock that are gone, sorted
	Optional []Optional
}

// Optional is a dependency that a newly resolved entry can use but the pack
// does not have.
type Optional struct {
	Parent    string
	Source    model.Source
	ProjectID string
}

// NoFile is one entry that cannot be resolved because no source has a file for
// the pack, or none has the project.
type NoFile struct {
	Key string
	// Parent is the entry that needs it, when the manifest does not ask for it.
	Parent string
	Reason string
}

// UnresolvedError lists every entry without a file. It wraps the *model.Error
// that says the same in words.
type UnresolvedError struct {
	Entries []NoFile
	err     error
}

func (e *UnresolvedError) Error() string { return e.err.Error() }

// Unwrap returns the error in words.
func (e *UnresolvedError) Unwrap() error { return e.err }

type pack struct {
	minecraft     string
	accept        []string // other Minecraft versions, tried in this order
	loader        string
	loaderVersion string
}

// Resolve re-resolves the named keys against the manifest and returns a new
// lock; current is not modified and may be nil. Manifest keys that the lock
// does not request yet are resolved too, and every entry is when the Minecraft
// version or loader changed. Other entries are copied unchanged unless a
// dependency demands an exact version of one.
func (r *Resolver) Resolve(ctx context.Context, m *manifest.Manifest, current *lock.Lock, keys []string) (Result, error) {
	s := newSession(r, m, current)
	jobs, err := s.plan(keys)
	if err != nil {
		return Result{}, err
	}
	first, err := s.resolveAll(ctx, jobs)
	if err != nil {
		return Result{}, err
	}
	frontier := make([]string, 0, len(jobs))
	for i, j := range jobs {
		s.put(j.key, first[i])
		frontier = append(frontier, j.key)
	}
	if err := s.existingConstraints(ctx); err != nil {
		return Result{}, err
	}
	if err := s.expand(ctx, frontier); err != nil {
		return Result{}, err
	}
	return s.finish(ctx)
}

// plan removes dropped requests and lists what to resolve, sorted by key.
func (s *session) plan(keys []string) ([]job, error) {
	todo := map[string]bool{}
	for _, k := range keys {
		todo[k] = true
	}
	for k, e := range s.entries {
		if _, _, ok := s.manifest.Find(k); !ok && e.Request != nil {
			e.Request = nil
			s.entries[k] = e
		}
	}
	for _, t := range model.Types() {
		for k := range s.manifest.Table(t) {
			if _, locked := s.entries[k]; !locked && slices.Contains(s.resolver.Leave, k) {
				continue
			}
			if e, ok := s.entries[k]; !ok || e.Request == nil || s.packChanged {
				todo[k] = true
			}
		}
	}
	if s.packChanged {
		// Dependencies are rebuilt; the old entries are kept aside so that
		// whatever is still needed keeps its key and source.
		for k, e := range s.entries {
			if _, _, ok := s.manifest.Find(k); !ok {
				s.stash[k] = e
				delete(s.entries, k)
			}
		}
	}
	var jobs []job
	for _, k := range slices.Sorted(maps.Keys(todo)) {
		entry, t, inManifest := s.manifest.Find(k)
		old, locked := s.entries[k]
		if !inManifest && !locked {
			if _, stashed := s.stash[k]; stashed || s.removed(k) {
				continue
			}
			return nil, &model.Error{Code: model.CodeNotFound, Message: k + " is not in the pack", Hint: "Check the name with packdex ls", Entries: []string{k}, Err: nil}
		}
		j := job{key: k, typ: t, req: entry.Request, old: nil, from: nil, exact: "", parent: "", dependency: !inManifest}
		if locked {
			j.old = &old
		}
		if !inManifest {
			j.typ = old.Type
			// Only a dependency can be named for update; one just removed from
			// the manifest is left for pruning.
			if old.Source.Counterpart() == "" || s.wasRequested(k) {
				continue
			}
		}
		if j.old != nil && j.old.Type != j.typ {
			j.old = nil
		}
		j.from = candidates(k, j.req, j.old, s.manifest.Prefer)
		jobs = append(jobs, j)
	}
	return jobs, nil
}

func (s *session) wasRequested(key string) bool {
	return s.current != nil && s.current.Entries[key].Request != nil
}

func (s *session) removed(key string) bool {
	if s.current == nil {
		return false
	}
	_, ok := s.current.Entries[key]
	return ok
}

func (s *session) resolveAll(ctx context.Context, jobs []job) ([]resolved, error) {
	out := make([]resolved, len(jobs))
	needs := platform.Needs{Projects: nil, Releases: nil, Hashes: nil, Newest: nil}
	for _, j := range jobs {
		if len(j.from) == 0 || j.from[0].source != model.Modrinth {
			continue
		}
		needs.Projects = append(needs.Projects, j.from[0].ref)
		if j.exact != "" || j.req.Pin != "" {
			continue
		}
		q := platform.NewestQuery{
			Project: j.from[0].ref, SHA512: "",
			Filter: FilterFor(j.typ, s.pack.minecraft, s.pack.loader), Channel: j.req.Channel,
		}
		// The locked file finds the project's newest one in one step.
		if j.old != nil {
			if file := j.old.Files[model.Modrinth]; file.Hashes.SHA512 != "" {
				q.Project, q.SHA512 = file.ProjectID, file.Hashes.SHA512
			}
		}
		needs.Newest = append(needs.Newest, q)
	}
	s.warm(ctx, needs)
	// Every entry that has no file is named, not only the first.
	failed := make([]error, len(jobs))
	err := s.parallel(len(jobs), func(i int) error {
		var err error
		out[i], err = s.resolver.resolveJob(ctx, s.pack, jobs[i])
		if code := model.CodeOf(err); err != nil && (code == model.CodeNoVersion || code == model.CodeNotFound) {
			failed[i], err = err, nil
		}
		return err
	})
	if err != nil {
		return out, err
	}
	err = model.JoinErrors(failed, "entries cannot be resolved", "Nothing was changed. Remove or change these entries and run the command again")
	if err == nil {
		return out, nil
	}
	unresolved := &UnresolvedError{Entries: nil, err: err}
	for i, j := range jobs {
		if failed[i] != nil {
			unresolved.Entries = append(unresolved.Entries, NoFile{Key: j.key, Parent: j.parent, Reason: failed[i].Error()})
		}
	}
	return out, unresolved
}

// warm fetches from Modrinth in bulk what the next step asks for one by one.
func (s *session) warm(ctx context.Context, n platform.Needs) {
	platform.Warm(ctx, s.resolver.Platforms[model.Modrinth], n)
}

// parallel runs fn for 0..n-1 with bounded concurrency. The error of the lowest
// index is returned, so results do not depend on completion order.
func (s *session) parallel(n int, fn func(i int) error) error {
	errs := make([]error, n)
	slots := make(chan struct{}, max(1, cmp.Or(s.resolver.Concurrency, defaultConcurrency)))
	var wg sync.WaitGroup
	for i := range n {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			errs[i] = fn(i)
		})
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// finish prunes, checks the result, pairs what was resolved and builds it.
func (s *session) finish(ctx context.Context) (Result, error) {
	for k, deps := range s.edges {
		e := s.entries[k]
		e.Dependencies = slices.Sorted(maps.Keys(deps))
		s.entries[k] = e
	}
	out := &lock.Lock{Minecraft: s.manifest.Minecraft, Loader: s.manifest.Loader, Entries: s.entries}
	lock.Prune(out)
	if err := s.incompatibilities(ctx, out); err != nil {
		return Result{}, err
	}
	if err := s.requirements(out); err != nil {
		return Result{}, err
	}
	// Pairing comes first: it can tell the side, which the next check needs.
	if err := s.pair(ctx, out); err != nil {
		return Result{}, err
	}
	if err := duplicateModIDs(out, s.manifest); err != nil {
		return Result{}, err
	}
	s.warnUnstable(out)
	s.warnOtherMinecraft(out)
	var removed []string
	if s.current != nil {
		for k := range s.current.Entries {
			if _, ok := out.Entries[k]; !ok {
				removed = append(removed, k)
			}
		}
		slices.Sort(removed)
	}
	return Result{Lock: out, Warnings: s.warnings, Removed: removed, Optional: s.optionals(out)}, nil
}

// optionals lists the optional dependencies of new files that out lacks.
func (s *session) optionals(out *lock.Lock) []Optional {
	var missing []Optional
	for _, k := range slices.Sorted(maps.Keys(s.found)) {
		e, ok := out.Entries[k]
		if !ok || !s.changed(k) {
			continue
		}
		for _, d := range s.found[k].deps {
			o := Optional{Parent: k, Source: e.Source, ProjectID: d.ProjectID}
			if d.Kind == platform.DependencyOptional && d.ProjectID != "" && s.match(out.Entries, o.Source, o.ProjectID) == "" && !slices.Contains(missing, o) {
				missing = append(missing, o)
			}
		}
	}
	return missing
}

// warnUnstable names new dependency files that are betas or alphas because the
// project has nothing more stable (SPEC section 5.2).
func (s *session) warnUnstable(out *lock.Lock) {
	for _, k := range slices.Sorted(maps.Keys(s.found)) {
		channel := s.found[k].unstable
		e, ok := out.Entries[k]
		if channel == "" || !ok {
			continue
		}
		if s.current != nil && s.current.Entries[k].File().FileID == e.File().FileID {
			continue
		}
		s.warnings = append(s.warnings, model.Warning{
			Code:    WarnUnstable,
			Message: fmt.Sprintf("dependency %s has no release file for this pack; using %s %s", k, channel, e.Version),
			Entries: []string{k},
		})
	}
}

// warnOtherMinecraft names new files that are for an accepted Minecraft version
// instead of the pack's.
func (s *session) warnOtherMinecraft(out *lock.Lock) {
	for _, k := range slices.Sorted(maps.Keys(s.found)) {
		e, ok := out.Entries[k]
		if !ok || e.Minecraft == "" || !s.changed(k) {
			continue
		}
		s.warnings = append(s.warnings, model.Warning{
			Code:    WarnOtherMinecraft,
			Message: fmt.Sprintf("%s has no file for Minecraft %s; using %s for %s", k, s.pack.minecraft, e.Version, e.Minecraft),
			Entries: []string{k},
		})
	}
}

// requirements checks the loader and Minecraft versions that the jars in the
// result declare against the pack (PLAN-loader-version D4). Freshly resolved
// entries are always checked; stored ranges are re-checked when the pack
// versions changed, so a loader version bump needs no re-download. Entries
// that were force-accepted once are not re-flagged on unrelated resolves.
// With Force the failure is a warning.
func (s *session) requirements(l *lock.Lock) error {
	var failed []error
	for _, k := range slices.Sorted(maps.Keys(l.Entries)) {
		e, ok := l.Entries[k]
		if !ok || e.Type != model.TypeMod || len(e.Requirements) == 0 {
			continue
		}
		if _, resolved := s.found[k]; !resolved && !s.packChanged {
			continue
		}
		for _, u := range loader.CheckRequirements(s.pack.minecraft, s.pack.loaderVersion, e.Requirements) {
			if len(u.Unreadable) > 0 {
				s.warnings = append(s.warnings, model.Warning{
					Code:    model.CodeIntegrity,
					Message: fmt.Sprintf("%s: cannot read the %s range %s; it was not checked", k, checkableName(u.ID), strings.Join(u.Unreadable, " and ")),
					Entries: []string{k},
				})
			}
			if len(u.Ranges) == 0 {
				continue
			}
			message := fmt.Sprintf("%s needs %s %s, but the pack has %s",
				k, checkableName(u.ID), strings.Join(u.Ranges, " and "), u.Have)
			if !s.resolver.Force {
				failed = append(failed, &model.Error{
					Code:    model.CodeLoaderUnsatisfied,
					Message: message,
					Hint:    unsatisfiedHint,
					Entries: []string{k},
					Err:     nil,
				})
				continue
			}
			s.warnings = append(s.warnings, model.Warning{
				Code: model.CodeLoaderUnsatisfied, Message: message, Entries: []string{k},
			})
		}
	}
	return model.JoinErrors(failed, "requirements do not fit the pack", unsatisfiedHint)
}

const unsatisfiedHint = "Change the versions in packdex.toml, or pin another file; --force on add, install or update accepts it"

// checkableName says what a required mod ID means for a person.
func checkableName(id string) string {
	switch id {
	case "minecraft":
		return "Minecraft"
	case model.LoaderNeoForge:
		return "NeoForge"
	default:
		return "Forge"
	}
}

// duplicateModIDs rejects two entries that would load the same mod together.
// Entries that start off, or never share a side, may (SPEC section 3.5).
func duplicateModIDs(l *lock.Lock, m *manifest.Manifest) error {
	type owner struct {
		key  string
		side model.Side
	}
	seen := map[string][]owner{}
	for _, k := range slices.Sorted(maps.Keys(l.Entries)) {
		e := l.Entries[k]
		settings, _, _ := m.Find(k)
		if e.Type != model.TypeMod || !settings.StartsOn() {
			continue
		}
		side := cmp.Or(settings.Side, e.Side, model.SideBoth)
		for _, id := range slices.Sorted(maps.Keys(e.Mods)) {
			for _, o := range seen[id] {
				if o.side == side || o.side == model.SideBoth || side == model.SideBoth {
					return &model.Error{
						Code:    model.CodeConflict,
						Message: fmt.Sprintf("%s and %s both contain the mod %q", o.key, k, id),
						Hint:    "Remove one of them",
						Entries: []string{o.key, k},
						Err:     nil,
					}
				}
			}
			seen[id] = append(seen[id], owner{key: k, side: side})
		}
	}
	return nil
}

func (s *session) pair(ctx context.Context, out *lock.Lock) error {
	keys := slices.DeleteFunc(slices.Sorted(maps.Keys(s.found)), func(k string) bool {
		e, ok := out.Entries[k]
		return !ok || e.Source.Counterpart() == ""
	})
	paired := make([]lock.Entry, len(keys))
	entries := make([]lock.Entry, len(keys))
	for i, k := range keys {
		entries[i] = out.Entries[k]
	}
	WarmPairing(ctx, s.resolver.Platforms, entries)
	err := s.parallel(len(keys), func(i int) error {
		k := keys[i]
		p := Pairer{Platforms: s.resolver.Platforms, Catalog: s.resolver.Catalog, Fingerprint: nil}
		if fetch := s.resolver.Fetch; fetch != nil {
			p.Fingerprint = func(ctx context.Context, f model.FileRef) (uint32, error) {
				d, err := fetch(ctx, k, f)
				return d.Hashes.Fingerprint, err
			}
		}
		f := s.found[k]
		e, err := p.Pair(ctx, Subject{
			Entry: out.Entries[k], Minecraft: s.pack.minecraft, Loader: s.pack.loader,
			Published: f.published, CounterpartID: f.hint,
		})
		if err != nil {
			return named(k, k, err)
		}
		paired[i] = s.enrich(ctx, e)
		return nil
	})
	if err != nil {
		return err
	}
	for i, k := range keys {
		out.Entries[k] = paired[i]
		if s.current == nil {
			continue
		}
		was, ok := s.current.Entries[k]
		if ok && was.Pairing.Paired() && !paired[i].Pairing.Paired() {
			s.warnings = append(s.warnings, model.Warning{
				Code: model.CodeNotFound,
				Message: fmt.Sprintf("%s: the new file has no matching %s file yet; pairing is now %s",
					k, paired[i].Source.Counterpart(), paired[i].Pairing),
				Entries: []string{k},
			})
		}
	}
	return nil
}

// enrich takes license and side from Modrinth, since CurseForge says neither.
// Failing to is harmless.
func (s *session) enrich(ctx context.Context, e lock.Entry) lock.Entry {
	rec, ok := e.Files[model.Modrinth]
	pl := s.resolver.Platforms[model.Modrinth]
	if ok && pl != nil && (e.License == "" || e.Side == "") {
		if proj, err := pl.Project(ctx, rec.ProjectID); err == nil {
			e.License = cmp.Or(e.License, proj.License)
			e.Side = cmp.Or(e.Side, proj.Side)
		}
	}
	e.Side = cmp.Or(e.Side, defaultSide(e.Type))
	return e
}

// defaultSide is used when no platform says where an entry runs.
func defaultSide(t model.Type) model.Side {
	if t == model.TypeMod {
		return model.SideBoth
	}
	return model.SideClient
}
