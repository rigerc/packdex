package resolve

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/rigerc/packdex/internal/jar"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

// Download is what fetching a file tells us about it.
type Download struct {
	Hashes model.Hashes // complete
	Size   int64
	// Metadata is that of a mod jar.
	Metadata jar.Metadata
}

// GitHubPicker chooses the release asset for a github entry.
type GitHubPicker interface {
	Pick(ctx context.Context, repo, tag, asset string, channel model.Channel) (platform.Release, error)
}

// candidate is one place to resolve an entry from.
type candidate struct {
	source model.Source
	ref    string // project ID or slug
}

// job asks for one entry to be resolved.
type job struct {
	key    string // "" for a new dependency
	typ    model.Type
	req    manifest.Request
	old    *lock.Entry
	from   []candidate // platform sources, in order
	exact  string      // version ID demanded by a dependency
	parent string      // for error messages about new dependencies
	// dependency marks an entry that is not in the manifest, so nobody could
	// have set a channel for it.
	dependency bool
}

// resolved is the outcome of a job.
type resolved struct {
	entry     lock.Entry
	deps      []platform.Dependency
	published time.Time
	slug      string
	hint      string        // counterpart project ID known from the old entry
	unstable  model.Channel // set when a dependency had nothing more stable
}

func override(req manifest.Request, s model.Source) string {
	if s == model.CurseForge {
		return req.CurseForge
	}
	return req.Modrinth
}

// candidates lists where a manifest or existing entry may be resolved from.
func candidates(key string, req manifest.Request, old *lock.Entry, prefer []model.Source) []candidate {
	var sources []model.Source
	switch {
	case req.Source != "":
		sources = []model.Source{req.Source}
	case old != nil && old.Source.Counterpart() != "":
		// Updates stay on the current source.
		sources = []model.Source{old.Source}
	default:
		sources = prefer
		if len(sources) == 0 {
			sources = []model.Source{model.Modrinth, model.CurseForge}
		}
	}
	out := make([]candidate, 0, len(sources))
	for _, s := range sources {
		ref := override(req, s)
		if ref == "" && old != nil && (old.Request == nil || override(*old.Request, s) == "") {
			ref = old.Files[s].ProjectID
		}
		out = append(out, candidate{source: s, ref: cmp.Or(ref, key)})
	}
	return out
}

// resolveJob resolves one entry. Errors name it.
func (r *Resolver) resolveJob(ctx context.Context, p pack, j job) (resolved, error) {
	var (
		out resolved
		err error
	)
	switch j.req.Source {
	case model.GitHub:
		out, err = r.fromGitHub(ctx, p, j)
	case model.URL, model.Local:
		out, err = r.fromFile(ctx, p, j)
	default:
		out, err = r.fromPlatforms(ctx, p, j)
		for _, channel := range []model.Channel{model.ChannelBeta, model.ChannelAlpha} {
			if !j.dependency || model.CodeOf(err) != model.CodeNoVersion {
				break
			}
			j.req.Channel = channel
			out, err = r.fromPlatforms(ctx, p, j)
			out.unstable = channel
		}
	}
	if err != nil {
		name := j.key
		if name == "" {
			name = fmt.Sprintf("dependency %s of %s", j.from[0].ref, j.parent)
		}
		err = named(name, cmp.Or(j.key, j.parent), err)
		return resolved{}, err
	}
	return out, nil
}

// named adds the entry to an error without losing its code or hint.
func named(name, key string, err error) error {
	var me *model.Error
	if !errors.As(err, &me) {
		return fmt.Errorf("%s: %w", name, err)
	}
	return &model.Error{Code: me.Code, Message: name + ": " + me.Message, Hint: me.Hint, Entries: []string{key}, Err: me.Err}
}

// fromPlatforms tries every source for the pack's Minecraft version, and only
// then the other versions it accepts.
func (r *Resolver) fromPlatforms(ctx context.Context, p pack, j job) (resolved, error) {
	out, first := r.fromSources(ctx, p, j, p.minecraft)
	if model.CodeOf(first) != model.CodeNoVersion {
		return out, first
	}
	for _, version := range p.accept {
		out, err := r.fromSources(ctx, p, j, version)
		switch model.CodeOf(err) {
		case model.CodeNoVersion, model.CodeNotFound, model.CodeKeyMissing:
			if err != nil {
				continue
			}
		}
		if err == nil {
			out.entry.Minecraft = version
		}
		return out, err
	}
	if len(p.accept) > 0 {
		var me *model.Error
		if errors.As(first, &me) {
			return resolved{}, &model.Error{Code: me.Code, Message: me.Message + "; accept_minecraft (" + strings.Join(p.accept, ", ") + ") did not help", Hint: me.Hint, Entries: me.Entries, Err: me.Err}
		}
	}
	return resolved{}, first
}

// fromSources tries the sources of a job for one Minecraft version.
func (r *Resolver) fromSources(ctx context.Context, p pack, j job, minecraft string) (resolved, error) {
	var failures []error
	for _, c := range j.from {
		out, err := r.fromPlatform(ctx, p, j, c, minecraft)
		if err == nil {
			return out, nil
		}
		switch model.CodeOf(err) {
		case model.CodeNotFound, model.CodeNoVersion, model.CodeKeyMissing:
			failures = append(failures, named(string(c.source), j.key, err))
		default:
			// A silent switch of source on a network failure would change the pack.
			return resolved{}, err
		}
	}
	if len(failures) == 0 {
		return resolved{}, &model.Error{Code: model.CodeNoVersion, Message: "no source to try", Hint: "Set sources.prefer or source", Entries: nil, Err: nil}
	}
	// The most telling failure decides the code: a missing version over a
	// missing project over a missing key.
	rank := func(err error) int {
		switch model.CodeOf(err) {
		case model.CodeNoVersion:
			return 0
		case model.CodeNotFound:
			return 1
		default:
			return 2
		}
	}
	best := slices.MinFunc(failures, func(a, b error) int { return cmp.Compare(rank(a), rank(b)) })
	var me *model.Error
	hint := ""
	if errors.As(best, &me) {
		hint = me.Hint
	}
	messages := make([]string, 0, len(failures))
	for _, f := range failures {
		messages = append(messages, f.Error())
	}
	return resolved{}, &model.Error{Code: model.CodeOf(best), Message: strings.Join(messages, "; "), Hint: hint, Entries: nil, Err: nil}
}

// choose applies rule to a project's releases. The newest release is enough when
// the platform told it in bulk and the rule accepts it; else the list decides.
func choose(ctx context.Context, pl platform.Platform, projectID string, rule Rule) (platform.Release, error) {
	filter := rule.filter()
	if newest, ok := platform.Newest(pl, projectID, filter, rule.Channel); ok && rule.Pin == "" {
		if rel, err := ChooseRelease([]platform.Release{newest}, rule); err == nil {
			return rel, nil
		}
	}
	releases, err := pl.Releases(ctx, projectID, filter)
	if err != nil {
		return platform.Release{}, err
	}
	return ChooseRelease(releases, rule)
}

func (r *Resolver) fromPlatform(ctx context.Context, p pack, j job, c candidate, minecraft string) (resolved, error) {
	var none resolved
	pl := r.Platforms[c.source]
	if pl == nil {
		if c.source == model.CurseForge {
			return none, &model.Error{Code: model.CodeKeyMissing, Message: "no CurseForge API key", Hint: "Set CURSEFORGE_API_KEY", Entries: nil, Err: nil}
		}
		return none, &model.Error{Code: model.CodeInternal, Message: "no client for " + string(c.source), Hint: "", Entries: nil, Err: nil}
	}
	proj, err := pl.Project(ctx, c.ref)
	if err != nil {
		return none, err
	}
	// A new dependency takes its kind from the project, not from its parent.
	if j.key == "" && proj.Type != "" {
		j.typ = proj.Type
	}
	rule := Rule{Minecraft: minecraft, Pack: p.minecraft, Loader: p.loader, Type: j.typ, Channel: j.req.Channel, Pin: cmp.Or(j.exact, j.req.Pin)}
	rel, err := choose(ctx, pl, proj.ID, rule)
	if err != nil {
		// The unfiltered list only improves the message. CurseForge sends it 50
		// files at a time, which is too many requests for that.
		if model.CodeOf(err) == model.CodeNoVersion && minecraft == p.minecraft && c.source != model.CurseForge {
			if all, listErr := pl.Releases(ctx, proj.ID, platform.Filter{Minecraft: "", Loaders: nil}); listErr == nil {
				if _, better := ChooseRelease(all, rule); better != nil {
					err = better
				}
			}
		}
		return none, err
	}

	file := rel.File
	file.Source = c.source
	file.ProjectID = cmp.Or(file.ProjectID, proj.ID)
	if c.source == model.CurseForge && file.Distribution == nil {
		file.Distribution = proj.Distribution
	}
	out := resolved{entry: lock.Entry{}, deps: rel.Dependencies, published: rel.Published, slug: proj.Slug, hint: "", unstable: ""}
	unchanged := j.old != nil && j.old.Source == c.source && j.old.File().FileID == file.FileID
	if unchanged {
		out.entry = cloneEntry(*j.old)
	} else {
		out.entry = newEntry(j.typ, proj.Name, rel.Version, file)
	}
	e := &out.entry
	e.Minecraft = "" // set again when it is not the pack's
	e.License = cmp.Or(e.License, proj.License)
	e.Side = cmp.Or(e.Side, proj.Side)
	out.hint = hintFrom(j.old, file)

	needsHash := c.source == model.CurseForge && e.File().Hashes.SHA512 == ""
	needsIDs := (!unchanged || p.otherLoader) && j.typ == model.TypeMod && r.Fetch != nil
	if !needsHash && !needsIDs {
		return out, nil
	}
	if r.Fetch == nil {
		return none, &model.Error{Code: model.CodeInternal, Message: "a download is needed but none is configured", Hint: "", Entries: nil, Err: nil}
	}
	got := e.File()
	d, err := r.Fetch(ctx, cmp.Or(j.key, proj.Slug), got)
	if err != nil {
		return none, err
	}
	got.Hashes = mergeHashes(got.Hashes, d.Hashes)
	got.Size = cmp.Or(got.Size, d.Size)
	e.Files[e.Source] = got
	if needsIDs {
		ReadInto(e, p.loader, d.Metadata)
	}
	return out, nil
}

// hintFrom returns the counterpart project of the old entry, if the new file
// still belongs to the same project.
func hintFrom(old *lock.Entry, file model.FileRef) string {
	if old == nil || old.Files[file.Source].ProjectID != file.ProjectID {
		return ""
	}
	return old.Files[file.Source.Counterpart()].ProjectID
}

func newEntry(t model.Type, name, version string, file model.FileRef) lock.Entry {
	var e lock.Entry
	e.Type = t
	e.Name = name
	e.Version = version
	e.Source = file.Source
	e.Pairing = model.PairPending
	if file.Source.Counterpart() == "" {
		e.Pairing = model.PairNone
		e.Side = defaultSide(t)
	}
	e.Files = map[model.Source]model.FileRef{file.Source: file}
	return e
}

func (r *Resolver) fromGitHub(ctx context.Context, p pack, j job) (resolved, error) {
	if r.GitHub == nil {
		return resolved{}, &model.Error{Code: model.CodeInternal, Message: "no GitHub client", Hint: "", Entries: nil, Err: nil}
	}
	rel, err := r.GitHub.Pick(ctx, j.req.Repo, j.req.Tag, j.req.Asset, j.req.Channel)
	if err != nil {
		return resolved{}, err
	}
	file := rel.File
	file.Source = model.GitHub
	file.Repo = cmp.Or(file.Repo, j.req.Repo)
	if o := j.old; o != nil && o.Source == model.GitHub {
		was := o.File()
		if was.Repo == file.Repo && was.Tag == file.Tag && was.Filename == file.Filename && was.Size == file.Size {
			return resolved{entry: cloneEntry(*o), deps: nil, published: rel.Published, slug: "", hint: ""}, nil
		}
	}
	if r.Fetch == nil {
		return resolved{}, &model.Error{Code: model.CodeInternal, Message: "a download is needed but none is configured", Hint: "", Entries: nil, Err: nil}
	}
	d, err := r.Fetch(ctx, j.key, file)
	if err != nil {
		return resolved{}, err
	}
	file.Hashes = mergeHashes(file.Hashes, d.Hashes)
	file.Size = cmp.Or(file.Size, d.Size)
	name := cmp.Or(rel.Name, j.key)
	if j.old != nil {
		name = j.old.Name
	}
	e := newEntry(j.typ, name, cmp.Or(rel.Version, file.Tag), file)
	if j.typ == model.TypeMod {
		ReadInto(&e, p.loader, d.Metadata)
	}
	return resolved{entry: e, deps: nil, published: rel.Published, slug: "", hint: ""}, nil
}

// fromFile handles url and local entries, which are known only by their bytes.
func (r *Resolver) fromFile(ctx context.Context, p pack, j job) (resolved, error) {
	var file model.FileRef
	file.Source = j.req.Source
	name := ""
	if j.req.Source == model.Local {
		file.Path = j.req.Path
		name = path.Base(j.req.Path)
	} else {
		file.URL = j.req.URL
		file.Hashes.SHA512 = j.req.SHA512
		u, err := url.Parse(j.req.URL)
		if err != nil {
			// The parse error would repeat the URL, which may carry a token.
			return resolved{}, &model.Error{Code: model.CodeManifestInvalid, Message: "url cannot be parsed", Hint: "Fix the url field", Entries: nil, Err: nil}
		}
		name = path.Base(u.Path)
	}
	if err := model.CheckFilename(name); err != nil {
		return resolved{}, &model.Error{Code: model.CodeUnsafePath, Message: fmt.Sprintf("unusable file name %q", name), Hint: "The url or path must end in a plain file name", Entries: nil, Err: err}
	}
	file.Filename = name
	if r.Fetch == nil {
		return resolved{}, &model.Error{Code: model.CodeInternal, Message: "a download is needed but none is configured", Hint: "", Entries: nil, Err: nil}
	}
	d, err := r.Fetch(ctx, j.key, file)
	if err != nil {
		return resolved{}, err
	}
	file.Hashes = mergeHashes(file.Hashes, d.Hashes)
	file.Size = d.Size
	if o := j.old; o != nil && o.Source == file.Source {
		was := o.File()
		if was.Hashes.SHA512 == file.Hashes.SHA512 && was.URL == file.URL && was.Path == file.Path {
			return resolved{entry: cloneEntry(*o), deps: nil, published: time.Time{}, slug: "", hint: ""}, nil
		}
	}
	stem := strings.TrimSuffix(name, path.Ext(name))
	e := newEntry(j.typ, stem, stem, file)
	if j.typ == model.TypeMod {
		ReadInto(&e, p.loader, d.Metadata)
	}
	return resolved{entry: e, deps: nil, published: time.Time{}, slug: "", hint: ""}, nil
}
