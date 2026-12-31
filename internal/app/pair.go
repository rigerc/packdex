package app

import (
	"context"
	"maps"
	"slices"

	"github.com/rigerc/packdex/internal/catalog"
	"github.com/rigerc/packdex/internal/fetch"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/resolve"
)

// Paired is the outcome for one entry.
type Paired struct {
	Key    string        `json:"key"`
	Name   string        `json:"name"`
	Source model.Source  `json:"source"`
	From   model.Pairing `json:"from"`
	To     model.Pairing `json:"to"`
}

// PairResult is the data of packdex pair.
type PairResult struct {
	Entries []Paired `json:"entries"`
}

// pairEntry looks the counterpart of one entry up again.
func (d *Deps) pairEntry(ctx context.Context, p *Pack, e lock.Entry) (lock.Entry, error) {
	fetcher := d.Fetcher(p.Dir)
	pairer := resolve.Pairer{
		Platforms: d.Platforms, Catalog: d.Catalog,
		Fingerprint: func(ctx context.Context, f model.FileRef) (uint32, error) {
			got, err := fetcher.Fetch(ctx, f)
			return got.Hashes.Fingerprint, err
		},
	}
	var s resolve.Subject
	s.Entry, s.Minecraft, s.Loader = e, p.Manifest.Minecraft, p.Manifest.Loader.Name
	return pairer.Pair(ctx, s)
}

// Pair retries the pending and size pairings, or the one named. fileID sets the
// counterpart of the named entry by hand.
func (d *Deps) Pair(ctx context.Context, dir, key, fileID string) (PairResult, []model.Warning, error) {
	out := PairResult{Entries: []Paired{}}
	if fileID != "" && key == "" {
		return out, nil, usage("--file needs the entry to pair", "")
	}
	pack, err := d.openFrom(dir)
	if err != nil {
		return out, nil, err
	}
	var keys []string
	if key != "" {
		e, ok := pack.Lock.Entries[key]
		if !ok {
			return out, nil, unknownKey(key)
		}
		if e.Source.Counterpart() == "" {
			return out, nil, usage(key+" comes from "+string(e.Source)+", which has no counterpart", "")
		}
		keys = []string{key}
	} else {
		for _, k := range slices.Sorted(maps.Keys(pack.Lock.Entries)) {
			e := pack.Lock.Entries[k]
			if e.Source.Counterpart() != "" && (e.Pairing == model.PairPending || e.Pairing == model.PairSize) {
				keys = append(keys, k)
			}
		}
	}
	if fileID == "" {
		entries := make([]lock.Entry, len(keys))
		fetcher := d.Fetcher(pack.Dir)
		for i, k := range keys {
			entries[i] = withFingerprint(ctx, fetcher, pack.Lock.Entries[k])
		}
		resolve.WarmPairing(ctx, d.Platforms, entries)
	}
	next := copyEntries(pack.Lock)
	for _, k := range keys {
		e := pack.Lock.Entries[k]
		var paired lock.Entry
		if fileID == "" {
			paired, err = d.pairEntry(ctx, pack, e)
		} else {
			paired, err = d.pairManually(ctx, k, e, fileID)
		}
		if err != nil {
			return out, nil, err
		}
		next.Entries[k] = paired
		out.Entries = append(out.Entries, Paired{Key: k, Name: e.Name, Source: e.Source, From: e.Pairing, To: paired.Pairing})
	}
	if err := lock.Validate(next, pack.Manifest); err != nil {
		return out, nil, err
	}
	pack.Lock = next
	return out, nil, pack.Save()
}

// withFingerprint adds what the lock does not store for a Modrinth file, so that
// CurseForge can be asked for all files at once. It downloads nothing.
func withFingerprint(ctx context.Context, fetcher *fetch.Fetcher, e lock.Entry) lock.Entry {
	file := e.File()
	if e.Source != model.Modrinth || file.Hashes.Fingerprint != 0 {
		return e
	}
	if got, ok := fetcher.Cached(ctx, file); ok {
		file.Hashes.Fingerprint = got.Hashes.Fingerprint
		e.Files = maps.Clone(e.Files)
		e.Files[e.Source] = file
	}
	return e
}

// pairManually records the file the user chose, after checking that it belongs
// to the counterpart project.
func (d *Deps) pairManually(ctx context.Context, key string, e lock.Entry, fileID string) (lock.Entry, error) {
	other := e.Source.Counterpart()
	if old, ok := e.Files[other]; ok && e.Pairing.Exact() {
		if old.FileID == fileID {
			return e, nil
		}
		return e, &model.Error{Code: model.CodeConflict, Message: key + " is already paired with an identical file, " + old.FileID, Hint: "An exact pairing is not replaced", Entries: []string{key}, Err: nil}
	}
	id := identityOf(key, e)
	projectID := id.ID(other)
	if projectID == "" {
		mapped, err := d.Catalog.Lookup(ctx, catalog.Ref{Source: e.Source, Value: e.File().ProjectID, Type: e.Type})
		if err != nil && model.CodeOf(err) != model.CodeNotFound {
			return e, err
		}
		projectID = mapped.ID(other)
		if id.ModDexID == 0 {
			id.ModDexID = mapped.ModDexID
		}
		id.ModrinthID, id.CurseForgeID = cmpString(id.ModrinthID, mapped.ModrinthID), cmpString(id.CurseForgeID, mapped.CurseForgeID)
	}
	if projectID == "" {
		return e, &model.Error{Code: model.CodeNotFound, Message: key + " has no known " + string(other) + " project", Hint: "Without one the file cannot be checked", Entries: []string{key}, Err: nil}
	}
	file, err := d.fileOf(ctx, id, other, projectID, fileID, e.Type)
	if err != nil {
		return e, err
	}
	file.Source, file.ProjectID = other, cmpString(file.ProjectID, projectID)
	wrong := file.ProjectID != projectID || file.FileID != fileID
	if wrong {
		return e, &model.Error{Code: model.CodeNotFound, Message: fileID + " is not a file of the " + string(other) + " project of " + key, Hint: "Check the file ID", Entries: []string{key}, Err: nil}
	}
	e.Files = maps.Clone(e.Files)
	e.Files[other] = file
	e.Pairing = model.PairManual
	return e, nil
}

// fileOf reads one file record from the platform, or from the catalog when
// there is no key for it.
func (d *Deps) fileOf(ctx context.Context, id catalog.Identity, on model.Source, projectID, fileID string, t model.Type) (model.FileRef, error) {
	if pl := d.Platforms[on]; pl != nil {
		r, err := pl.Release(ctx, projectID, fileID)
		return r.File, err
	}
	var none model.FileRef
	list, err := d.Catalog.Counterparts(ctx, id, on, resolve.FilterFor(t, "", ""))
	if err != nil {
		return none, err
	}
	for _, c := range list.Items {
		if c.File.FileID == fileID {
			return c.File, nil
		}
	}
	return none, &model.Error{Code: model.CodeNotFound, Message: "no file " + fileID + " in the " + string(on) + " project", Hint: "Check the file ID, or set CURSEFORGE_API_KEY", Entries: nil, Err: nil}
}

func cmpString(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
