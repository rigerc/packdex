package app

import (
	"cmp"
	"context"
	"errors"
	"io"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/rigerc/packdex/internal/catalog"
	"github.com/rigerc/packdex/internal/jar"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
	"github.com/rigerc/packdex/internal/resolve"
)

// AddOptions are the arguments of packdex add.
type AddOptions struct {
	Refs     []string
	Type     model.Type
	Source   model.Source
	Pin      string
	Channel  model.Channel
	Side     model.Side
	Optional bool
	Asset    string
	Tag      string
	Force    bool
	DryRun   bool
	// Choose picks one of several matches. nil fails with CodeAmbiguous.
	Choose func(ref string, choices []string) (string, error)
	// seen is given the pack as it is when the add is done, before it is saved.
	seen func(*Pack)
}

// Statuses of an added reference.
const (
	StatusAdded    = "added"
	StatusPromoted = "promoted" // was only a dependency
	StatusPresent  = "present"
	StatusSwitched = "switched"
)

// Added says what happened to one reference.
type Added struct {
	Key     string        `json:"key"`
	Name    string        `json:"name"`
	Type    model.Type    `json:"type"`
	Status  string        `json:"status"`
	Version string        `json:"version"`
	Source  model.Source  `json:"source"`
	Pairing model.Pairing `json:"pairing"`
}

// AddResult is the data of packdex add.
type AddResult struct {
	Entries []Added  `json:"entries"`
	Changes []Change `json:"changes"`
	// Optional lists what the added entries can use but the pack lacks.
	Optional []Suggestion `json:"optional"`
	// Missing lists, for add --missing, the mods that jars need and nothing in
	// the pack has, with the projects that were found to provide each.
	Missing []MissingMod `json:"missing,omitempty"`
	DryRun  bool         `json:"dry_run"`
}

// Suggestion is an optional dependency that is not in the pack.
type Suggestion struct {
	For    string       `json:"for"` // key of the entry that can use it
	Slug   string       `json:"slug"`
	Name   string       `json:"name"`
	Source model.Source `json:"source"`
}

// adding is the state of one add.
type adding struct {
	d        *Deps
	pack     *Pack
	dir      string
	opts     AddOptions
	added    []Added
	keys     []string
	expect   map[string]catalog.Identity
	copied   []string            // jars to delete unless the pack is saved
	known    map[string]knownJar // files that a platform has, by path
	exact    []string            // keys that must get the file given, not the newest
	warnings []model.Warning
}

func (o AddOptions) check() error {
	switch {
	case len(o.Refs) == 0:
		return usage("name something to add", "")
	case len(o.Refs) > 1 && (o.Pin != "" || o.Tag != "" || o.Asset != ""):
		return usage("--pin, --tag and --asset apply to one project at a time", "")
	case o.Type != "" && !slices.Contains(model.Types(), o.Type):
		return usage("--type must be mod, resourcepack or shader", "")
	case o.Side != "" && o.Side != model.SideBoth && o.Side != model.SideClient && o.Side != model.SideServer:
		return usage("--side must be both, client or server", "")
	case o.Channel != "" && o.Channel != model.ChannelRelease && o.Channel != model.ChannelBeta && o.Channel != model.ChannelAlpha:
		return usage("--channel must be release, beta or alpha", "")
	case o.Source != "" && !slices.Contains([]model.Source{model.Modrinth, model.CurseForge, model.GitHub, model.URL, model.Local}, o.Source):
		return usage("--source must be modrinth, curseforge, github, url or local", "")
	}
	return nil
}

// Add puts projects into the pack around dir and resolves them.
func (d *Deps) Add(ctx context.Context, dir string, o AddOptions) (AddResult, []model.Warning, error) {
	out := AddResult{Entries: []Added{}, Changes: []Change{}, Optional: []Suggestion{}, DryRun: o.DryRun}
	if err := o.check(); err != nil {
		return out, nil, err
	}
	pack, err := d.openFrom(dir)
	if err != nil {
		return out, nil, err
	}
	a := &adding{d: d, pack: pack, dir: dir, opts: o, added: nil, keys: nil, expect: map[string]catalog.Identity{}, copied: nil, known: map[string]knownJar{}, exact: nil, warnings: nil}
	saved := false
	defer func() {
		if !saved {
			for _, f := range a.copied {
				_ = os.Remove(f) // our own copy of a file that still exists elsewhere
			}
		}
	}()
	before := pack.Lock
	if err := a.all(ctx); err != nil {
		return out, a.warnings, err
	}
	if len(a.keys) > 0 {
		warnings, optional, err := d.sync(ctx, pack, a.keys, o.Force, nil)
		a.warnings = append(a.warnings, warnings...)
		if err != nil {
			return out, a.warnings, err
		}
		if err := a.verify(); err != nil {
			return out, a.warnings, err
		}
		if err := a.release(); err != nil {
			return out, a.warnings, err
		}
		out.Optional = append(out.Optional, d.suggest(ctx, pack.Lock, a.keys, optional)...)
		if o.seen != nil {
			o.seen(pack)
		}
		if !o.DryRun {
			if err := pack.Save(); err != nil {
				return out, a.warnings, err
			}
			saved = true
		}
	}
	out.Changes = diffLocks(before, pack.Lock)
	for _, x := range a.added {
		if e, ok := pack.Lock.Entries[x.Key]; ok {
			x.Name, x.Type, x.Version, x.Source, x.Pairing = e.Name, e.Type, e.Version, e.Source, e.Pairing
		}
		out.Entries = append(out.Entries, x)
	}
	return out, a.warnings, nil
}

// suggest names the optional dependencies of the added keys. What cannot be
// looked up is left out: this is only advice.
func (d *Deps) suggest(ctx context.Context, l *lock.Lock, keys []string, optional []resolve.Optional) []Suggestion {
	ids := map[model.Source][]string{}
	for _, o := range optional {
		if slices.Contains(keys, o.Parent) {
			ids[o.Source] = append(ids[o.Source], o.ProjectID)
		}
	}
	projects := map[model.Source]map[string]platform.Project{}
	for source, wanted := range ids {
		if pl := d.Platforms[source]; pl != nil {
			slices.Sort(wanted)
			if found, err := pl.Projects(ctx, slices.Compact(wanted)); err == nil {
				projects[source] = found
			}
		}
	}
	var out []Suggestion
	for _, o := range optional {
		p, ok := projects[o.Source][o.ProjectID]
		// The pack may have it from the other platform.
		if _, present := l.Entries[p.Slug]; ok && !present && slices.Contains(keys, o.Parent) {
			out = append(out, Suggestion{For: o.Parent, Slug: p.Slug, Name: p.Name, Source: o.Source})
		}
	}
	return out
}

// verify rejects a project that resolution swapped for a namesake: with no
// version on the chosen platform, the other one is tried by slug.
func (a *adding) verify() error {
	for _, key := range slices.Sorted(maps.Keys(a.expect)) {
		id, e := a.expect[key], a.pack.Lock.Entries[key]
		if id.ID(e.Source) != e.File().ProjectID {
			return &model.Error{
				Code:    model.CodeNoVersion,
				Message: id.Name + " has no version for Minecraft " + a.pack.Manifest.Minecraft + " on the platform it was chosen from",
				Hint:    "Try another platform with --source", Entries: []string{key}, Err: nil,
			}
		}
	}
	return nil
}

// all puts every ref into the manifest. Refs that are wrong are reported
// together, so that a long list does not have to be fixed one by one.
func (a *adding) all(ctx context.Context) error {
	all := platform.NeedsOf{}
	for _, raw := range a.opts.Refs {
		r, err := parseRef(a.dir, raw)
		if err != nil || r.kind != refPlatform {
			continue
		}
		source := cmpSource(a.opts.Source, r.source)
		if source != model.CurseForge {
			source = model.Modrinth // asked first
		}
		needs := all.On(source)
		needs.Projects = append(needs.Projects, r.value)
	}
	all.Warm(ctx, a.d.Platforms)
	if err := a.recognise(ctx); err != nil {
		return err
	}
	var failed []error
	for _, raw := range a.opts.Refs {
		err := a.one(ctx, raw)
		switch model.CodeOf(err) {
		case model.CodeNotFound, model.CodeAmbiguous, model.CodeUsage, model.CodeNoVersion, model.CodeKeyMissing:
			if err != nil {
				failed = append(failed, &refError{name: a.name(raw), err: err})
				a.opts.Choose = nil // an answer would be lost
			}
		default:
			if err != nil {
				return err
			}
		}
	}
	if len(failed) == 1 {
		return errors.Unwrap(failed[0])
	}
	return model.JoinErrors(failed, "of "+strconv.Itoa(len(a.opts.Refs))+" cannot be added", "Nothing was added. Correct or leave out these and run add again")
}

// refError says which ref failed and what it could have meant.
type refError struct {
	name string
	err  error
}

func (e *refError) Unwrap() error { return e.err }

func (e *refError) Error() string {
	var me *model.Error
	if !errors.As(e.err, &me) {
		return e.name + ": " + e.err.Error()
	}
	text := e.name + ": " + me.Message
	if len(me.Entries) > 0 {
		text += " (" + strings.Join(me.Entries, ", ") + ")"
	}
	return text
}

// name is raw as it may be shown: without the query of a URL, which may hold a
// token.
func (a *adding) name(raw string) string {
	if r, err := parseRef(a.dir, raw); err == nil {
		return display(r)
	}
	if strings.Contains(raw, "://") {
		return "an address"
	}
	return raw
}

func (a *adding) one(ctx context.Context, raw string) error {
	r, err := parseRef(a.dir, raw)
	if err != nil {
		return err
	}
	if a.opts.Source == model.GitHub && r.kind == refPlatform && strings.Contains(raw, "/") {
		r.kind = refGitHub
	}
	want := map[refKind]model.Source{refGitHub: model.GitHub, refURL: model.URL, refLocal: model.Local}[r.kind]
	if a.opts.Source != "" && (want != "" && a.opts.Source != want || want == "" && a.opts.Source.Counterpart() == "") {
		return usage("--source "+string(a.opts.Source)+" does not fit "+display(r), "")
	}
	if want != "" && want != model.GitHub && a.opts.Pin != "" {
		return usage("a file cannot be pinned; it is already exact", "")
	}
	if (a.opts.Tag != "" || a.opts.Asset != "") && r.kind != refGitHub {
		return usage("--tag and --asset are for GitHub repositories", "")
	}
	switch r.kind {
	case refGitHub:
		return a.github(r)
	case refURL:
		return a.url(ctx, r)
	case refLocal:
		return a.local(ctx, r)
	default:
		return a.platform(ctx, r)
	}
}

// display names a ref without the query of a URL.
func display(r ref) string {
	switch r.kind {
	case refURL:
		u, err := url.Parse(r.value)
		if err != nil {
			return "that URL"
		}
		return u.Host + u.Path
	case refLocal:
		return filepath.Base(r.value)
	default:
		return r.value
	}
}

// policy applies the flags that decide how a file is used.
func (a *adding) policy(e *manifest.Entry) {
	e.Side, e.Optional = a.opts.Side, a.opts.Optional
}

func (a *adding) present(key string) {
	var x Added
	x.Key, x.Status = key, StatusPresent
	if e, _, ok := a.pack.Manifest.Find(key); ok {
		x.Name, x.Source = key, e.Source
	}
	a.added = append(a.added, x)
	message := key + " is already in the pack"
	o := a.opts
	if o.Pin != "" || o.Channel != "" || o.Side != "" || o.Optional || o.Tag != "" || o.Asset != "" {
		message += "; the given flags were not applied, use packdex pin or edit packdex.toml"
	}
	a.warnings = append(a.warnings, model.Warning{Code: model.CodeConflict, Message: message, Entries: []string{key}})
}

func (a *adding) put(key, status string, t model.Type, e manifest.Entry) error {
	if err := a.pack.setEntry(t, key, e); err != nil {
		return err
	}
	a.keys = append(a.keys, key)
	var x Added
	x.Key, x.Status, x.Type = key, status, t
	a.added = append(a.added, x)
	return nil
}

func (a *adding) taken(key string) bool {
	_, _, inManifest := a.pack.Manifest.Find(key)
	_, inLock := a.pack.Lock.Entries[key]
	return inManifest || inLock
}

func (a *adding) newKey(name string) (string, error) {
	return model.KeyFromSlug(name, a.taken)
}

// entryWhere returns the manifest key matching ok, or "".
func (a *adding) entryWhere(ok func(key string, e manifest.Entry) bool) string {
	for _, t := range model.Types() {
		table := a.pack.Manifest.Table(t)
		for _, key := range slices.Sorted(maps.Keys(table)) {
			if ok(key, table[key]) {
				return key
			}
		}
	}
	return ""
}

func (a *adding) typeOr(t model.Type) model.Type {
	if a.opts.Type != "" {
		return a.opts.Type
	}
	if t != "" {
		return t
	}
	return model.TypeMod
}

func (a *adding) github(r ref) error {
	var e manifest.Entry
	e.Source, e.Repo = model.GitHub, r.value
	e.Tag, e.Asset, e.Channel = r.tag, a.opts.Asset, a.opts.Channel
	// A release is pinned by its tag.
	for _, tag := range []string{a.opts.Tag, a.opts.Pin} {
		if tag != "" {
			e.Tag = tag
		}
	}
	if e.Asset == "" && r.assetName != "" {
		e.Asset = globLiteral(r.assetName)
	}
	a.policy(&e)
	if key := a.entryWhere(func(_ string, x manifest.Entry) bool { return strings.EqualFold(x.Repo, r.value) }); key != "" {
		a.present(key)
		return nil
	}
	key, err := a.newKey(path.Base(r.value))
	if err != nil {
		return err
	}
	return a.put(key, StatusAdded, a.typeOr(""), e)
}

// globLiteral escapes a file name for use as an asset glob.
func globLiteral(name string) string {
	return strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`).Replace(name)
}

// nameOf prefers the mod ID inside a jar over its file name.
func nameOf(file, filename, loaderName string) string {
	// Broken metadata is reported when the entry is resolved.
	if read, err := jar.Read(file, loaderName); err == nil && len(read.Mods) > 0 {
		return slices.Min(slices.Collect(maps.Keys(read.Mods)))
	}
	return strings.TrimSuffix(filename, path.Ext(filename))
}

func (a *adding) url(ctx context.Context, r ref) error {
	if key := a.entryWhere(func(_ string, x manifest.Entry) bool { return x.URL == r.value }); key != "" {
		a.present(key)
		return nil
	}
	u, err := url.Parse(r.value)
	if err != nil {
		return usage("that URL cannot be parsed", "")
	}
	name := path.Base(u.Path)
	if err := model.CheckFilename(name); err != nil {
		return usage("the URL must end in a file name", "")
	}
	var f model.FileRef
	f.Source, f.URL, f.Filename = model.URL, r.value, name
	got, err := a.d.Fetcher(a.pack.Dir).Fetch(ctx, f)
	if err != nil {
		return err
	}
	var e manifest.Entry
	e.Source, e.URL, e.SHA512 = model.URL, r.value, got.Hashes.SHA512
	a.policy(&e)
	key, err := a.newKey(nameOf(got.Path, name, a.pack.Manifest.Loader.Name))
	if err != nil {
		return err
	}
	return a.put(key, StatusAdded, a.typeOr(""), e)
}

func (a *adding) local(ctx context.Context, r ref) error {
	if jar, ok := a.known[r.value]; ok {
		return a.fromPlatform(ctx, r, jar)
	}
	rel, err := a.intoJars(r.value)
	if err != nil {
		return err
	}
	if key := a.entryWhere(func(_ string, x manifest.Entry) bool { return x.Path == rel }); key != "" {
		a.present(key)
		return nil
	}
	var e manifest.Entry
	e.Source, e.Path = model.Local, rel
	a.policy(&e)
	key, err := a.newKey(nameOf(r.value, filepath.Base(r.value), a.pack.Manifest.Loader.Name))
	if err != nil {
		return err
	}
	return a.put(key, StatusAdded, a.typeOr(""), e)
}

// intoJars returns the pack path of file, copying it into jars/ if it is
// elsewhere.
func (a *adding) intoJars(file string) (string, error) {
	root, err := filepath.EvalSymlinks(a.pack.Dir)
	if err != nil {
		return "", err
	}
	target, err := filepath.EvalSymlinks(file)
	if err != nil {
		return "", err
	}
	if rel, err := filepath.Rel(root, target); err == nil && strings.HasPrefix(filepath.ToSlash(rel), "jars/") {
		return filepath.ToSlash(rel), nil
	}
	name := filepath.Base(file)
	if err := model.CheckFilename(name); err != nil {
		return "", err
	}
	rel := "jars/" + name
	dest, err := model.SafeJoin(a.pack.Dir, rel)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(dest); !errors.Is(err, fs.ErrNotExist) {
		want, _, werr := jar.HashFile(target)
		have, _, herr := jar.HashFile(dest)
		if werr != nil || herr != nil || want.SHA512 != have.SHA512 {
			return "", &model.Error{Code: model.CodeConflict, Message: rel + " already exists with other content", Hint: "Rename the file you are adding", Entries: nil, Err: nil}
		}
		return rel, nil
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o750); err != nil {
		return "", writeError(dest, err)
	}
	if err := copyNew(target, dest); err != nil {
		return "", writeError(dest, err)
	}
	a.copied = append(a.copied, dest)
	return rel, nil
}

func copyNew(from, to string) (err error) {
	in, err := os.Open(from) // #nosec G304 -- the file the user asked to add
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()                                     // read-only
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) // #nosec G302 G304 -- a jar in the pack, shared like its other files
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err = errors.Join(err, out.Close()); err != nil {
		return errors.Join(err, os.Remove(to))
	}
	return nil
}

// matchIdentity returns the lock key holding the project, or "".
func matchIdentity(l *lock.Lock, id catalog.Identity) string {
	for _, key := range slices.Sorted(maps.Keys(l.Entries)) {
		for _, s := range []model.Source{model.Modrinth, model.CurseForge} {
			if rec, ok := l.Entries[key].Files[s]; ok && id.ID(s) != "" && rec.ProjectID == id.ID(s) {
				return key
			}
		}
	}
	return ""
}

// lookup finds a project, asking the user to choose when several match.
func (a *adding) lookup(ctx context.Context, q catalog.Ref) (catalog.Identity, error) {
	id, err := a.d.Catalog.Lookup(ctx, q)
	if model.CodeOf(err) != model.CodeAmbiguous {
		return id, err
	}
	choices := choicesOf(err)
	if len(choices) == 0 {
		return id, err
	}
	if a.opts.Choose == nil {
		return id, &model.Error{Code: model.CodeAmbiguous, Message: q.Value + " matches several projects", Hint: "Run add again with one of these", Entries: choices, Err: nil}
	}
	picked, err := a.opts.Choose(q.Value, choices)
	if err != nil {
		return id, err
	}
	r, err := parseRef(a.dir, picked)
	if err != nil {
		return id, err
	}
	return a.d.Catalog.Lookup(ctx, catalog.Ref{Source: r.source, Value: r.value, Type: q.Type})
}

// choicesOf lists the matches of an ambiguous lookup as mr: and cf: refs.
func choicesOf(err error) []string {
	var service *catalog.ServiceError
	var out []string
	if errors.As(err, &service) {
		for _, c := range service.Candidates {
			if c.ModrinthID != "" {
				out = append(out, "mr:"+c.ModrinthID)
			}
			if c.CurseForgeID != "" {
				out = append(out, "cf:"+c.CurseForgeID)
			}
		}
	}
	var me *model.Error
	if len(out) == 0 && errors.As(err, &me) {
		for _, e := range me.Entries {
			if strings.HasPrefix(e, "mr:") || strings.HasPrefix(e, "cf:") {
				out = append(out, e)
			}
		}
	}
	return out
}

func (a *adding) platform(ctx context.Context, r ref) error {
	source := a.opts.Source
	if source != "" && r.source != "" && source != r.source {
		return usage("--source "+string(source)+" contradicts the "+string(r.source)+" reference", "")
	}
	pin := a.opts.Pin
	if r.pin != "" {
		if pin != "" && pin != r.pin {
			return usage("--pin contradicts the version in the URL", "")
		}
		pin = r.pin
	}

	// A bare name may be a key of the pack.
	key := ""
	if r.source == "" && a.taken(r.value) {
		key = r.value
	}
	var id catalog.Identity
	if key == "" {
		var err error
		id, err = a.lookup(ctx, catalog.Ref{Source: cmpSource(r.source, source), Value: r.value, Type: cmpType(a.opts.Type, r.typ)})
		if err != nil {
			return err
		}
		key = a.find(id)
	}
	if key != "" {
		return a.existing(ctx, key, id, r, pin)
	}
	return a.fresh(ctx, id, r, pin)
}

// find returns the pack key already holding a looked up project.
func (a *adding) find(id catalog.Identity) string {
	if key := matchIdentity(a.pack.Lock, id); key != "" {
		return key
	}
	// Entries added by hand are not locked yet.
	return a.entryWhere(func(key string, e manifest.Entry) bool {
		if _, locked := a.pack.Lock.Entries[key]; locked || e.Source != "" && e.Source.Counterpart() == "" {
			return false
		}
		named := func(override, projectID string) bool {
			if override == "" {
				override = key
			}
			return projectID != "" && (override == projectID || override == id.Slug)
		}
		return named(e.Modrinth, id.ModrinthID) || named(e.CurseForge, id.CurseForgeID)
	})
}

// existing handles a project that the pack already has: it gives a dependency
// a request, switches the source when asked, or does nothing.
func (a *adding) existing(ctx context.Context, key string, found catalog.Identity, r ref, pin string) error {
	e, t, requested := a.pack.Manifest.Find(key)
	locked, inLock := a.pack.Lock.Entries[key]
	switchTo := a.opts.Source
	current := e.Source
	if inLock {
		current = locked.Source
	}
	switching := switchTo != "" && switchTo != current && (inLock || e.Source != "")
	if requested && !switching {
		a.present(key)
		return nil
	}
	status := StatusPromoted
	if requested {
		status = StatusSwitched
	} else {
		t = locked.Type
		e = manifest.Entry{}
		e.Channel = a.opts.Channel
		a.policy(&e)
		e.Pin = pin
		// A dependency whose key took a suffix needs its slug written down.
		if rec, ok := locked.Files[current]; ok && a.d.Platforms[current] != nil {
			slug, _, err := a.slugOn(ctx, current, rec.ProjectID)
			if err != nil {
				return err
			}
			setOverride(&e, current, slug, key)
		}
	}
	if target := cmpSource(switchTo, r.source); target != "" && target != current {
		id, err := a.counterpart(ctx, key, locked, found, target)
		if err != nil {
			return err
		}
		slug, _, err := a.slugOn(ctx, target, id.ID(target))
		if err != nil {
			return err
		}
		e.Source = target
		setOverride(&e, target, slug, key)
		if requested {
			e.Repo, e.Tag, e.Asset, e.URL, e.SHA512, e.Path = "", "", "", "", "", ""
			if e.Pin != "" && pin == "" {
				a.warnings = append(a.warnings, model.Warning{Code: model.CodeConflict, Message: key + ": removed the pin " + e.Pin + ", which names a file of the old source", Entries: []string{key}})
			}
			e.Pin = pin
		}
		a.expect[key] = id
	}
	return a.put(key, status, t, e)
}

// counterpart finds the identity of an existing entry on another platform.
func (a *adding) counterpart(ctx context.Context, key string, e lock.Entry, found catalog.Identity, on model.Source) (catalog.Identity, error) {
	if found.ID(on) != "" {
		return found, nil
	}
	id := identityOf(key, e)
	if id.ID(on) != "" {
		return id, nil
	}
	if file := e.File(); file.ProjectID != "" && e.Source.Counterpart() != "" {
		mapped, err := a.d.Catalog.Lookup(ctx, catalog.Ref{Source: e.Source, Value: file.ProjectID, Type: e.Type})
		if err != nil && model.CodeOf(err) != model.CodeNotFound {
			return id, err
		}
		if mapped.ID(on) != "" {
			return mapped, nil
		}
	}
	// The user asked for this platform, so their name for it is good enough.
	return a.lookup(ctx, catalog.Ref{Source: on, Value: key, Type: e.Type})
}

// slugOn asks a platform for a project's slug and type.
func (a *adding) slugOn(ctx context.Context, s model.Source, id string) (string, model.Type, error) {
	pl := a.d.Platforms[s]
	if pl == nil {
		return "", "", &model.Error{Code: model.CodeKeyMissing, Message: "adding from " + string(s) + " needs an API key", Hint: "Set CURSEFORGE_API_KEY", Entries: nil, Err: nil}
	}
	p, err := pl.Project(ctx, id)
	if err != nil {
		return "", "", err
	}
	return p.Slug, p.Type, nil
}

func setOverride(e *manifest.Entry, s model.Source, slug, key string) {
	if slug == key {
		slug = ""
	}
	if s == model.CurseForge {
		e.CurseForge = slug
	} else {
		e.Modrinth = slug
	}
}

func (a *adding) fresh(ctx context.Context, id catalog.Identity, r ref, pin string) error {
	prefer := a.pack.Manifest.Prefer
	source := cmpSource(a.opts.Source, r.source)
	if source == "" {
		for _, s := range prefer {
			if id.ID(s) != "" && a.d.Platforms[s] != nil {
				source = s
				break
			}
		}
	}
	if source == "" {
		source = model.CurseForge // the only way to get here is a missing key
		if id.CurseForgeID == "" {
			source = model.Modrinth
		}
	}
	if id.ID(source) == "" {
		return &model.Error{Code: model.CodeNotFound, Message: r.value + " is not known on " + string(source), Hint: "Try the other platform", Entries: nil, Err: nil}
	}
	slug, t, err := a.slugOn(ctx, source, id.ID(source))
	if err != nil {
		return err
	}
	if t == "" {
		t = id.Type
	}
	if a.opts.Type != "" && t != "" && t != a.opts.Type {
		return usage(r.value+" is a "+string(t)+", not a "+string(a.opts.Type), "Leave out --type")
	}
	key, err := a.newKey(slug)
	if err != nil {
		return err
	}
	var e manifest.Entry
	e.Pin, e.Channel = pin, cmp.Or(a.opts.Channel, r.channel)
	a.policy(&e)
	if a.opts.Source != "" || len(prefer) > 0 && source != prefer[0] {
		e.Source = source
	}
	setOverride(&e, source, slug, key)
	// The other platform's slug may differ too; it is only a convenience.
	if other := source.Counterpart(); id.ID(other) != "" && a.d.Platforms[other] != nil {
		if otherSlug, _, err := a.slugOn(ctx, other, id.ID(other)); err == nil {
			setOverride(&e, other, otherSlug, key)
		}
	}
	if id.Name == "" {
		id.Name = r.value
	}
	a.expect[key] = id
	return a.put(key, StatusAdded, a.typeOr(t), e)
}

func cmpSource(a, b model.Source) model.Source {
	if a != "" {
		return a
	}
	return b
}

func cmpType(a, b model.Type) model.Type {
	if a != "" {
		return a
	}
	return b
}
