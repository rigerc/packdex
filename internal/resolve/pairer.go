package resolve

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/rigerc/packdex/internal/catalog"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

// Finder is the part of catalog.Catalog that resolution needs.
type Finder interface {
	Lookup(ctx context.Context, ref catalog.Ref) (catalog.Identity, error)
	Counterparts(ctx context.Context, id catalog.Identity, on model.Source, f platform.Filter) (catalog.Candidates, error)
}

// Pairer finds the counterpart file of a lock entry.
type Pairer struct {
	// Platforms without CurseForge means there is no API key.
	Platforms map[model.Source]platform.Platform
	Catalog   Finder // may be nil
	// Fingerprint returns the CurseForge fingerprint of a file, downloading it
	// if needed. It is only called when a CurseForge platform exists. May be nil.
	Fingerprint func(ctx context.Context, f model.FileRef) (uint32, error)
}

// WarmPairing fetches in bulk what pairing entries asks for.
func WarmPairing(ctx context.Context, platforms map[model.Source]platform.Platform, entries []lock.Entry) {
	all := platform.NeedsOf{}
	for _, e := range entries {
		other := e.Source.Counterpart()
		if other == "" || e.Pairing.Exact() {
			continue
		}
		own, needs := all.On(e.Source), all.On(other)
		own.Projects = append(own.Projects, e.File().ProjectID)
		if id := e.Files[other].ProjectID; id != "" {
			needs.Projects = append(needs.Projects, id)
		}
		// Each platform knows a file by its own hash.
		hash := model.Hashes{SHA1: e.File().Hashes.SHA1, SHA512: "", Fingerprint: 0}
		if other == model.CurseForge {
			hash = model.Hashes{SHA1: "", SHA512: "", Fingerprint: e.File().Hashes.Fingerprint}
		}
		if hash != (model.Hashes{}) {
			needs.Hashes = append(needs.Hashes, hash)
		}
	}
	all.Warm(ctx, platforms)
}

// Subject is what is being paired.
type Subject struct {
	Entry     lock.Entry
	Minecraft string
	Loader    string
	Published time.Time // of the source file; zero if unknown
	// CounterpartID is a known project ID on the other platform, e.g. from the
	// previous lock entry. It wins over the catalog.
	CounterpartID string
}

// pairing carries the state of one Pair call.
type pairing struct {
	*Pairer
	subject Subject
	entry   lock.Entry
	other   model.Source
}

// Pair returns a copy of the entry with the strongest pairing the evidence
// supports: sha1, then fingerprint, then size. It never weakens or removes a
// pairing. A missing key or an unreachable service leaves it unchanged.
func (p *Pairer) Pair(ctx context.Context, s Subject) (lock.Entry, error) {
	e := cloneEntry(s.Entry)
	other := e.Source.Counterpart()
	if other == "" {
		e.Pairing = model.PairNone
		maps.DeleteFunc(e.Files, func(src model.Source, _ model.FileRef) bool { return src != e.Source })
		return e, nil
	}
	if _, ok := e.Files[other]; !ok && e.Pairing.Paired() || e.Pairing == "" {
		e.Pairing = model.PairPending
	}
	if !e.Pairing.Paired() {
		delete(e.Files, other)
	}
	if e.Pairing.Exact() {
		return e, nil
	}
	run := pairing{Pairer: p, subject: s, entry: e, other: other}
	if err := run.find(ctx); err != nil {
		return cloneEntry(s.Entry), err
	}
	return run.entry, nil
}

func (p *pairing) find(ctx context.Context) error {
	// The counterpart of a file for another Minecraft version is for that one too.
	minecraft := cmp.Or(p.entry.Minecraft, p.subject.Minecraft)
	id, known, err := p.identity(ctx)
	if err != nil {
		return err
	}
	otherID := p.subject.CounterpartID
	if otherID == "" {
		otherID = p.entry.Files[p.other].ProjectID
	}
	if otherID == "" {
		otherID = id.ID(p.other)
	}
	cs := catalog.Candidates{Items: nil, Complete: false}
	if p.Catalog != nil && otherID != "" {
		if p.other == model.Modrinth {
			id.ModrinthID = otherID
		} else {
			id.CurseForgeID = otherID
		}
		filter := Rule{Minecraft: minecraft, Pack: p.subject.Minecraft, Loader: p.subject.Loader, Type: p.entry.Type, Channel: "", Pin: ""}.filter()
		got, err := p.Catalog.Counterparts(ctx, id, p.other, filter)
		if err != nil && !soft(ctx, err) {
			return err
		}
		if err == nil {
			cs = got
		}
	}
	for _, evidence := range []func(context.Context, catalog.Candidates) (bool, error){p.bySHA1, p.byFingerprint} {
		done, err := evidence(ctx, cs)
		if err != nil || done {
			return err
		}
	}
	if p.entry.Pairing.Strength() >= model.PairSize.Strength() {
		return nil
	}
	if otherID == "" {
		// Only a catalog that maps projects across platforms can say there is
		// no counterpart.
		if known && id.ModDexID != 0 {
			p.entry.Pairing = model.PairNone
		}
		return nil
	}
	return p.bySize(ctx, cs, otherID)
}

func (p *pairing) identity(ctx context.Context) (catalog.Identity, bool, error) {
	var zero catalog.Identity
	if p.Catalog == nil {
		return zero, false, nil
	}
	ref := catalog.Ref{Source: p.entry.Source, Value: p.entry.File().ProjectID, Type: p.entry.Type}
	id, err := p.Catalog.Lookup(ctx, ref)
	if err != nil {
		if soft(ctx, err) {
			return zero, false, nil
		}
		return zero, false, err
	}
	if p.entry.ModDexID == 0 {
		p.entry.ModDexID = id.ModDexID
	}
	return id, true, nil
}

func (p *pairing) bySHA1(ctx context.Context, cs catalog.Candidates) (bool, error) {
	sha1 := p.entry.File().Hashes.SHA1
	if sha1 == "" {
		return false, nil
	}
	if p.other == model.Modrinth {
		return p.byHash(ctx, model.Hashes{SHA1: sha1, SHA512: "", Fingerprint: 0}, model.PairSHA1)
	}
	for _, c := range cs.Items {
		if c.File.Hashes.SHA1 == sha1 {
			return p.accept(ctx, c.File, c.File.ProjectID, model.PairSHA1)
		}
	}
	return false, nil
}

func (p *pairing) byFingerprint(ctx context.Context, _ catalog.Candidates) (bool, error) {
	if p.other != model.CurseForge || p.Platforms[model.CurseForge] == nil {
		return false, nil
	}
	fp := p.entry.File().Hashes.Fingerprint
	if fp == 0 && p.Fingerprint != nil {
		var err error
		if fp, err = p.Fingerprint(ctx, p.entry.File()); err != nil {
			if soft(ctx, err) {
				return false, nil
			}
			return false, err
		}
	}
	if fp == 0 {
		return false, nil
	}
	return p.byHash(ctx, model.Hashes{SHA1: "", SHA512: "", Fingerprint: fp}, model.PairFingerprint)
}

func (p *pairing) byHash(ctx context.Context, h model.Hashes, value model.Pairing) (bool, error) {
	pl := p.Platforms[p.other]
	if pl == nil {
		return false, nil
	}
	found, err := pl.ByHash(ctx, []model.Hashes{h})
	if err != nil {
		if soft(ctx, err) {
			return false, nil
		}
		return false, err
	}
	r, ok := found[h]
	if !ok {
		return false, nil
	}
	return p.accept(ctx, r.File, r.File.ProjectID, value)
}

func (p *pairing) bySize(ctx context.Context, cs catalog.Candidates, otherID string) error {
	file := p.entry.File()
	published := p.subject.Published
	sameSize := slices.ContainsFunc(cs.Items, func(c catalog.Candidate) bool { return c.File.Size == file.Size })
	if pl := p.Platforms[p.entry.Source]; published.IsZero() && sameSize && pl != nil {
		r, err := pl.Release(ctx, file.ProjectID, file.FileID)
		if err != nil && !soft(ctx, err) {
			return err
		}
		published = r.Published
	}
	value, c := PairBySize(file, p.entry.Version, published, cs, cmp.Or(p.entry.Minecraft, p.subject.Minecraft), p.subject.Loader)
	if c != nil {
		_, err := p.accept(ctx, c.File, otherID, value)
		return err
	}
	if value.Strength() > p.entry.Pairing.Strength() {
		p.entry.Pairing = value
	}
	return nil
}

// accept stores the counterpart record if it is complete enough for the lock.
func (p *pairing) accept(ctx context.Context, f model.FileRef, projectID string, value model.Pairing) (bool, error) {
	f.Source = p.other
	if f.ProjectID == "" {
		f.ProjectID = projectID
	}
	incomplete := func() bool {
		return f.Source == model.Modrinth && (f.URL == "" || f.Hashes.SHA1 == "" || f.Hashes.SHA512 == "")
	}
	// Catalog candidates may lack what a Modrinth record must have.
	if pl := p.Platforms[model.Modrinth]; incomplete() && pl != nil {
		r, err := pl.Release(ctx, f.ProjectID, f.FileID)
		if err != nil && !soft(ctx, err) {
			return false, err
		}
		if err == nil {
			f = r.File
			f.Source = p.other
		}
	}
	if incomplete() || f.ProjectID == "" || f.FileID == "" || f.Filename == "" || f.Size <= 0 {
		return false, nil
	}
	if old, ok := p.entry.Files[p.other]; ok && old.FileID == f.FileID {
		f.Hashes = mergeHashes(f.Hashes, old.Hashes)
		if f.Distribution == nil {
			f.Distribution = old.Distribution
		}
	}
	p.entry.Files[p.other] = f
	p.entry.Pairing = value
	return true, nil
}

func mergeHashes(a, b model.Hashes) model.Hashes {
	if a.SHA1 == "" {
		a.SHA1 = b.SHA1
	}
	if a.SHA512 == "" {
		a.SHA512 = b.SHA512
	}
	if a.Fingerprint == 0 {
		a.Fingerprint = b.Fingerprint
	}
	return a
}

// soft reports errors that mean "cannot tell right now" rather than a failure.
func soft(ctx context.Context, err error) bool {
	if ctx.Err() != nil {
		return false
	}
	if errors.Is(err, platform.ErrUnsupported) {
		return true
	}
	switch model.CodeOf(err) {
	case model.CodeKeyMissing, model.CodeNetwork, model.CodePlatform, model.CodeRateLimited,
		model.CodeUnauthorized, model.CodeManualDownload, model.CodeNotFound, model.CodeNoVersion, model.CodeAmbiguous:
		return true
	default:
		return false
	}
}

func cloneEntry(e lock.Entry) lock.Entry {
	e.Dependencies = slices.Clone(e.Dependencies)
	e.Mods = maps.Clone(e.Mods)
	e.NestedMods = maps.Clone(e.NestedMods)
	e.Requirements = maps.Clone(e.Requirements)
	e.Files = maps.Clone(e.Files)
	if e.Files == nil {
		e.Files = map[model.Source]model.FileRef{}
	}
	if e.Request != nil {
		r := *e.Request
		r.IgnoreDependencies = slices.Clone(r.IgnoreDependencies)
		e.Request = &r
	}
	return e
}
