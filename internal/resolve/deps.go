package resolve

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/rigerc/packdex/internal/catalog"
	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

// session is the working state of one Resolve call. Only the goroutine that
// called Resolve writes to it.
type session struct {
	resolver    *Resolver
	manifest    *manifest.Manifest
	current     *lock.Lock
	pack        pack
	packChanged bool

	entries  map[string]lock.Entry
	stash    map[string]lock.Entry      // old dependencies of a changed pack
	found    map[string]resolved        // entries resolved in this call
	edges    map[string]map[string]bool // their dependencies
	pins     map[string][]pinned
	excluded []excluded
	warnings []model.Warning
}

// pinned is a dependency's demand for an exact version.
type pinned struct {
	parent  string
	source  model.Source
	version string // version ID
}

// excluded is a declared incompatibility.
type excluded struct {
	parent  string
	source  model.Source
	project string
	version string
}

// wanted is one declared dependency being matched.
type wanted struct {
	parent  string
	source  model.Source
	project string
	version string
	id      catalog.Identity
	slug    string
}

func newSession(r *Resolver, m *manifest.Manifest, current *lock.Lock) *session {
	s := &session{
		resolver: r, manifest: m, current: current,
		pack:        pack{minecraft: m.Minecraft, accept: m.AcceptMinecraft, loader: m.Loader.Name, loaderVersion: m.Loader.Version, otherLoader: false},
		packChanged: false,
		entries:     map[string]lock.Entry{}, stash: map[string]lock.Entry{},
		found: map[string]resolved{}, edges: map[string]map[string]bool{},
		pins: map[string][]pinned{}, excluded: nil, warnings: nil,
	}
	if current != nil {
		s.pack.otherLoader = current.Loader.Name != m.Loader.Name
		s.packChanged = current.Minecraft != m.Minecraft || current.Loader != m.Loader
		for k, e := range current.Entries {
			s.entries[k] = cloneEntry(e)
		}
	}
	return s
}

// put stores a resolved entry under key.
func (s *session) put(key string, f resolved) {
	f.entry.Request = nil
	if m, _, ok := s.manifest.Find(key); ok {
		req := m.Request
		req.IgnoreDependencies = slices.Clone(req.IgnoreDependencies)
		f.entry.Request = &req
	}
	f.entry.Dependencies = nil
	s.entries[key] = f.entry
	s.found[key] = f
	s.edges[key] = map[string]bool{}
}

// changed reports whether key has a file the old lock did not have.
func (s *session) changed(key string) bool {
	e, ok := s.entries[key]
	if !ok {
		return false
	}
	if s.current == nil {
		return true
	}
	old, ok := s.current.Entries[key]
	if !ok || old.Source != e.Source {
		return true
	}
	a, b := old.File(), e.File()
	return a.FileID != b.FileID || a.Hashes.SHA512 != b.Hashes.SHA512 && a.Hashes.SHA512 != "" || a.Filename != b.Filename
}

// match finds the entry holding a project, or "".
func (s *session) match(entries map[string]lock.Entry, source model.Source, project string) string {
	if project == "" {
		return ""
	}
	for _, k := range slices.Sorted(maps.Keys(entries)) {
		if rec, ok := entries[k].Files[source]; ok && rec.ProjectID == project {
			return k
		}
	}
	return ""
}

func (s *session) matchWanted(entries map[string]lock.Entry, w wanted) string {
	if k := s.match(entries, w.source, w.project); k != "" {
		return k
	}
	other := w.source.Counterpart()
	return s.match(entries, other, w.id.ID(other))
}

// quiltStandIns maps the libraries of Fabric to those of Quilt that contain them
// and must not be loaded beside them: Fabric API to QSL, and Fabric Language Kotlin
// to Quilt Kotlin Libraries.
var quiltStandIns = map[model.Source]map[string]string{
	model.Modrinth:   {"P7dR8mSH": "qvIfYCYJ", "Ha28R6CL": "lwVhp9o5"},
	model.CurseForge: {"306612": "634179", "308769": "720410"},
}

// standIn finds the entry of a Quilt pack that contains a missing library, or "".
func (s *session) standIn(w wanted) string {
	if s.pack.loader != model.LoaderQuilt {
		return ""
	}
	for _, source := range []model.Source{model.Modrinth, model.CurseForge} {
		project := w.id.ID(source)
		if source == w.source {
			project = w.project
		}
		if other, ok := quiltStandIns[source][project]; ok {
			if key := s.match(s.entries, source, other); key != "" {
				return key
			}
		}
	}
	return ""
}

func matchModID(entries map[string]lock.Entry, mods map[string]string) string {
	for _, k := range slices.Sorted(maps.Keys(entries)) {
		if entries[k].Type != model.TypeMod {
			continue
		}
		for id := range entries[k].Mods {
			if _, ok := mods[id]; ok {
				return k
			}
		}
	}
	return ""
}

// lookup asks the catalog for the other platform's ID. Not knowing is fine:
// the mod ID inside the jar is the last line of defence.
func (s *session) lookup(ctx context.Context, source model.Source, project string) (catalog.Identity, error) {
	var none catalog.Identity
	if s.resolver.Catalog == nil {
		return none, nil
	}
	id, err := s.resolver.Catalog.Lookup(ctx, catalog.Ref{Source: source, Value: project, Type: ""})
	if err != nil && !soft(ctx, err) {
		return none, err
	}
	if err != nil {
		return none, nil
	}
	return id, nil
}

// existingConstraints reads what untouched entries declare, so that a change
// cannot silently break their exact versions or incompatibilities. It is best
// effort: the lock does not store these.
func (s *session) existingConstraints(ctx context.Context) error {
	if !slices.ContainsFunc(slices.Collect(maps.Keys(s.found)), s.changed) {
		return nil
	}
	var keys []string
	for _, k := range slices.Sorted(maps.Keys(s.entries)) {
		if _, ok := s.found[k]; !ok && s.resolver.Platforms[s.entries[k].Source] != nil {
			keys = append(keys, k)
		}
	}
	var locked []string
	for _, k := range keys {
		if e := s.entries[k]; e.Source == model.Modrinth {
			locked = append(locked, e.File().FileID)
		}
	}
	s.warm(ctx, platform.Needs{Projects: nil, Releases: locked, Hashes: nil, Newest: nil})
	deps := make([][]platform.Dependency, len(keys))
	err := s.parallel(len(keys), func(i int) error {
		e := s.entries[keys[i]]
		rel, err := s.resolver.Platforms[e.Source].Release(ctx, e.File().ProjectID, e.File().FileID)
		if err != nil && !soft(ctx, err) {
			return named(keys[i], keys[i], err)
		}
		deps[i] = rel.Dependencies
		return nil
	})
	if err != nil {
		return err
	}
	for i, k := range keys {
		source := s.entries[k].Source
		for _, d := range deps[i] {
			switch d.Kind {
			case platform.DependencyIncompatible:
				s.excluded = append(s.excluded, excluded{parent: k, source: source, project: d.ProjectID, version: d.VersionID})
			case platform.DependencyRequired:
				target := s.match(s.entries, source, d.ProjectID)
				if d.VersionID == "" || target == "" {
					continue
				}
				ignored, err := s.ignores(ctx, k, target, d.ProjectID)
				if err != nil {
					return err
				}
				if !ignored {
					s.pins[target] = append(s.pins[target], pinned{parent: k, source: source, version: d.VersionID})
				}
			case platform.DependencyOptional:
			}
		}
	}
	return nil
}

// expand adds required dependencies, one level at a time, until nothing is
// missing. Entries already resolved are not revisited, so cycles end.
func (s *session) expand(ctx context.Context, frontier []string) error {
	for {
		repinned, err := s.applyPins(ctx)
		if err != nil {
			return err
		}
		frontier = append(frontier, repinned...)
		slices.Sort(frontier)
		frontier = slices.Compact(frontier)
		if len(frontier) == 0 {
			return nil
		}
		wants, err := s.gather(ctx, frontier)
		if err != nil {
			return err
		}
		if frontier, err = s.add(ctx, wants); err != nil {
			return err
		}
	}
}

// gather lists the dependencies of the frontier with their cross-platform IDs.
func (s *session) gather(ctx context.Context, frontier []string) ([]wanted, error) {
	var wants []wanted
	for _, k := range frontier {
		source := s.entries[k].Source
		deps := slices.Clone(s.found[k].deps)
		slices.SortStableFunc(deps, func(a, b platform.Dependency) int {
			return cmp.Or(cmp.Compare(a.ProjectID, b.ProjectID), cmp.Compare(a.VersionID, b.VersionID))
		})
		for _, d := range deps {
			switch d.Kind {
			case platform.DependencyRequired:
				wants = append(wants, wanted{parent: k, source: source, project: d.ProjectID, version: d.VersionID, id: catalog.Identity{}, slug: ""})
			case platform.DependencyIncompatible:
				s.excluded = append(s.excluded, excluded{parent: k, source: source, project: d.ProjectID, version: d.VersionID})
			case platform.DependencyOptional:
			}
		}
	}
	needs := platform.Needs{Projects: nil, Releases: nil, Hashes: nil, Newest: nil}
	for _, w := range wants {
		if w.source != model.Modrinth {
			continue
		}
		needs.Projects = append(needs.Projects, w.project)
		if w.project == "" {
			needs.Releases = append(needs.Releases, w.version)
		}
	}
	s.warm(ctx, needs)
	err := s.parallel(len(wants), func(i int) error {
		return s.identify(ctx, &wants[i])
	})
	return wants, err
}

func (s *session) identify(ctx context.Context, w *wanted) error {
	pl := s.resolver.Platforms[w.source]
	if w.project == "" {
		rel, err := pl.Release(ctx, "", w.version)
		if err != nil {
			return named("dependency of "+w.parent, w.parent, err)
		}
		w.project = rel.File.ProjectID
	}
	ignores := len(s.ignored(w.parent)) > 0
	// The other platform's ID only helps to find what this one does not, and
	// the catalog allows few requests. An ignored key may be known by either.
	if ignores || s.match(s.entries, w.source, w.project) == "" {
		var err error
		if w.id, err = s.lookup(ctx, w.source, w.project); err != nil {
			return named("dependency of "+w.parent, w.parent, err)
		}
	}
	if ignores {
		proj, err := pl.Project(ctx, w.project)
		if err != nil && !soft(ctx, err) {
			return named("dependency of "+w.parent, w.parent, err)
		}
		w.slug = proj.Slug
	}
	return nil
}

// ignores reports whether parent ignores its dependency on a project, which is
// the entry key. As in add, the project's slug counts as well as the key.
func (s *session) ignores(ctx context.Context, parent, key, project string) (bool, error) {
	ignore := s.ignored(parent)
	if len(ignore) == 0 {
		return false, nil
	}
	if slices.Contains(ignore, key) {
		return true, nil
	}
	proj, err := s.resolver.Platforms[s.entries[parent].Source].Project(ctx, project)
	if err != nil && !soft(ctx, err) {
		return false, named("dependency of "+parent, parent, err)
	}
	return proj.Slug != "" && slices.Contains(ignore, proj.Slug), nil
}

func (s *session) ignored(parent string) []string {
	if req := s.entries[parent].Request; req != nil {
		return req.IgnoreDependencies
	}
	return nil
}

// link records that parent needs key.
func (s *session) link(w wanted, key string) {
	if edges, ok := s.edges[w.parent]; ok && key != w.parent {
		edges[key] = true
	}
	if w.version != "" {
		s.pins[key] = append(s.pins[key], pinned{parent: w.parent, source: w.source, version: w.version})
	}
}

// add matches each wanted dependency against the pack and resolves the missing
// ones. It returns the keys added.
func (s *session) add(ctx context.Context, wants []wanted) ([]string, error) {
	groups := map[string][]wanted{}
	for _, w := range wants {
		ignore := s.ignored(w.parent)
		key := s.matchWanted(s.entries, w)
		if slices.Contains(ignore, w.slug) || slices.Contains(ignore, key) || slices.Contains(ignore, s.matchWanted(s.stash, w)) {
			continue
		}
		if key == "" {
			// It stands in for any version of the other.
			if key = s.standIn(w); key != "" {
				w.version = ""
			}
		}
		if key != "" {
			s.link(w, key)
			continue
		}
		// One project named by a Modrinth and a CurseForge parent is one group.
		group := string(w.source) + ":" + w.project
		if w.source == model.CurseForge && w.id.ModrinthID != "" {
			group = string(model.Modrinth) + ":" + w.id.ModrinthID
		}
		groups[group] = append(groups[group], w)
	}

	names := slices.Sorted(maps.Keys(groups))
	jobs := make([]job, len(names))
	for i, name := range names {
		var err error
		if jobs[i], err = s.dependencyJob(groups[name]); err != nil {
			return nil, err
		}
	}
	found, err := s.resolveAll(ctx, jobs)
	if err != nil {
		return nil, err
	}

	var added []string
	for i, name := range names {
		f := found[i]
		key := cmp.Or(
			s.match(s.entries, f.entry.Source, f.entry.File().ProjectID),
			matchModID(s.entries, f.entry.Mods),
		)
		if key == "" {
			if key, err = s.newKey(jobs[i], f); err != nil {
				return nil, err
			}
			delete(s.stash, key)
			s.put(key, f)
			added = append(added, key)
		}
		for _, w := range groups[name] {
			if !slices.Contains(s.ignored(w.parent), key) {
				s.link(w, key)
			}
		}
	}
	return added, nil
}

// dependencyJob plans where a missing dependency comes from.
func (s *session) dependencyJob(group []wanted) (job, error) {
	// An exact version only exists on the platform that names it.
	w := group[0]
	if i := slices.IndexFunc(group, func(w wanted) bool { return w.version != "" }); i >= 0 {
		w = group[i]
	}
	for _, o := range group {
		if o.version != "" && o.source == w.source && o.version != w.version {
			return job{}, pinConflict(o.project, pinned{parent: w.parent, source: w.source, version: w.version},
				pinned{parent: o.parent, source: o.source, version: o.version})
		}
	}
	ids := map[model.Source]string{}
	for _, o := range group {
		ids[o.source] = o.project
		if other := o.source.Counterpart(); ids[other] == "" {
			ids[other] = o.id.ID(other)
		}
	}
	j := job{key: "", typ: model.TypeMod, req: manifest.Request{}, old: nil, from: nil, exact: w.version, parent: w.parent, dependency: true}
	if parent := s.entries[w.parent]; parent.Type != model.TypeMod {
		j.typ = parent.Type
	}
	for _, o := range group {
		if k := s.matchWanted(s.stash, o); k != "" {
			old := s.stash[k]
			j.key, j.old, j.typ = k, &old, old.Type
			break
		}
	}
	if j.exact != "" {
		j.from = []candidate{{source: w.source, ref: w.project}}
		return j, nil
	}
	order := slices.Clone(s.manifest.Prefer)
	if j.old != nil {
		order = []model.Source{j.old.Source}
	} else if !slices.Contains(order, w.source) {
		order = append(order, w.source)
	}
	for _, source := range order {
		ref := ids[source]
		if ref == "" && j.old != nil {
			ref = j.old.Files[source].ProjectID
		}
		if ref != "" {
			j.from = append(j.from, candidate{source: source, ref: ref})
		}
	}
	if len(j.from) == 0 {
		j.from = []candidate{{source: w.source, ref: w.project}}
	}
	return j, nil
}

func (s *session) newKey(j job, f resolved) (string, error) {
	taken := func(k string) bool {
		if _, ok := s.entries[k]; ok {
			return true
		}
		if _, ok := s.stash[k]; ok {
			return true
		}
		_, _, ok := s.manifest.Find(k)
		return ok
	}
	if j.key != "" {
		return j.key, nil
	}
	// A dependency matched by mod ID only after resolution keeps its old key.
	if k := matchModID(s.stash, f.entry.Mods); k != "" {
		return k, nil
	}
	key, err := model.KeyFromSlug(cmp.Or(f.slug, f.entry.Name, f.entry.File().ProjectID), taken)
	if err != nil {
		return "", named("dependency of "+j.parent, j.parent, err)
	}
	return key, nil
}

func pinConflict(name string, a, b pinned) error {
	parents := []string{a.parent, b.parent}
	slices.Sort(parents)
	return &model.Error{
		Code: model.CodeConflict,
		Message: fmt.Sprintf("%s and %s need different versions of %s: %s %s and %s %s",
			a.parent, b.parent, name, a.source, a.version, b.source, b.version),
		Hint:    "Update or remove one of them",
		Entries: parents,
		Err:     nil,
	}
}

// applyPins makes entries match the exact versions demanded of them, and
// returns those that had to be resolved again.
func (s *session) applyPins(ctx context.Context) ([]string, error) {
	var repinned []string
	for _, key := range slices.Sorted(maps.Keys(s.pins)) {
		pins := s.pins[key]
		// Demands of untouched entries alone leave an untouched entry as it is,
		// even where --force or an older tool let them disagree.
		if !s.changed(key) && !slices.ContainsFunc(pins, func(p pinned) bool { _, ok := s.found[p.parent]; return ok }) {
			continue
		}
		slices.SortStableFunc(pins, func(a, b pinned) int { return strings.Compare(a.parent, b.parent) })
		for i, p := range pins {
			if j := slices.IndexFunc(pins[:i], func(o pinned) bool { return o.source == p.source && o.version != p.version }); j >= 0 {
				return nil, pinConflict(key, pins[j], p)
			}
		}
		for _, p := range pins {
			again, err := s.applyPin(ctx, key, p)
			if err != nil {
				return nil, err
			}
			if again {
				repinned = append(repinned, key)
			}
		}
	}
	return repinned, nil
}

func (s *session) applyPin(ctx context.Context, key string, p pinned) (bool, error) {
	e := s.entries[key]
	if e.Files[p.source].FileID == p.version {
		return false, nil
	}
	m, _, inManifest := s.manifest.Find(key)
	conflict := &model.Error{
		Code:    model.CodeConflict,
		Message: fmt.Sprintf("%s needs %s version %s of %s, which has %s from %s", p.parent, p.source, p.version, key, e.Version, e.Source),
		Hint:    "Change the pin or source of " + key + ", or remove " + p.parent,
		Entries: []string{p.parent, key},
		Err:     nil,
	}
	slices.Sort(conflict.Entries)
	if e.Source != p.source {
		// The same version from the other platform satisfies the demand.
		rel, err := s.resolver.Platforms[p.source].Release(ctx, "", p.version)
		if err != nil {
			return false, named(key, key, err)
		}
		drop := append(slices.Clone(loader.FileTags(s.pack.loader, s.pack.minecraft)), s.pack.minecraft, "mc"+s.pack.minecraft)
		if slices.Equal(versionTokens(rel.Version, drop), versionTokens(e.Version, drop)) {
			return false, nil
		}
		return false, conflict
	}
	if inManifest && m.Pin != "" {
		return false, conflict
	}
	old := e
	j := job{key: key, typ: e.Type, req: m.Request, old: &old, from: nil, exact: p.version, parent: p.parent, dependency: !inManifest}
	if s.current != nil {
		if was, ok := s.current.Entries[key]; ok {
			j.old = &was
		}
	}
	j.from = []candidate{{source: p.source, ref: e.File().ProjectID}}
	f, err := s.resolver.resolveJob(ctx, s.pack, j)
	if err != nil {
		return false, err
	}
	s.put(key, f)
	return true, nil
}

// incompatibilities rejects declared conflicts that involve a changed entry.
func (s *session) incompatibilities(ctx context.Context, l *lock.Lock) error {
	for _, x := range s.excluded {
		if _, ok := l.Entries[x.parent]; !ok || x.project == "" {
			continue
		}
		key := s.match(l.Entries, x.source, x.project)
		if key == "" {
			id, err := s.lookup(ctx, x.source, x.project)
			if err != nil {
				return named(x.parent, x.parent, err)
			}
			key = s.match(l.Entries, x.source.Counterpart(), id.ID(x.source.Counterpart()))
		}
		if key == "" || key == x.parent || !s.changed(key) && !s.changed(x.parent) {
			continue
		}
		if rec, ok := l.Entries[key].Files[x.source]; x.version != "" && ok && rec.FileID != x.version {
			continue
		}
		message := fmt.Sprintf("%s is declared incompatible with %s", x.parent, key)
		entries := []string{x.parent, key}
		slices.Sort(entries)
		if !s.resolver.Force {
			return &model.Error{Code: model.CodeConflict, Message: message, Hint: "Remove one of them or use --force", Entries: entries, Err: nil}
		}
		s.warnings = append(s.warnings, model.Warning{Code: model.CodeConflict, Message: message, Entries: entries})
	}
	return nil
}
