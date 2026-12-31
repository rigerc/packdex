package app

import (
	"context"
	"slices"

	"github.com/rigerc/packdex/internal/model"
)

// PinResult is the data of packdex pin.
type PinResult struct {
	Key     string   `json:"key"`
	Pin     string   `json:"pin"` // "" after --remove
	Version string   `json:"version"`
	Changes []Change `json:"changes"`
}

// Pin holds an entry at version, or at its current one when version is "".
// remove releases it without moving it; update does that.
func (d *Deps) Pin(ctx context.Context, dir, key, version string, remove bool) (PinResult, []model.Warning, error) {
	out := PinResult{Key: key, Pin: "", Version: "", Changes: []Change{}}
	if remove && version != "" {
		return out, nil, usage("--remove takes no version", "")
	}
	pack, err := d.openFrom(dir)
	if err != nil {
		return out, nil, err
	}
	e, t, requested := pack.Manifest.Find(key)
	locked, inLock := pack.Lock.Entries[key]
	if !requested && !inLock {
		return out, nil, unknownKey(key)
	}
	var warnings []model.Warning
	if !requested {
		if remove {
			return out, nil, usage(key+" is only a dependency and has no pin", "")
		}
		t = locked.Type
		warnings = append(warnings, model.Warning{Code: model.CodeConflict, Message: key + " was only a dependency; it is now in packdex.toml", Entries: []string{key}})
	}
	source := e.Source
	if inLock {
		source = locked.Source
	}
	if source == model.URL || source == model.Local {
		return out, nil, usage(key+" is a single file and is always exact", "")
	}
	// A GitHub release is pinned by its tag, which resolution reads instead.
	field := &e.Pin
	if source == model.GitHub {
		field = &e.Tag
	}
	current := version == "" && !remove
	if current {
		if !inLock {
			return out, nil, usage(key+" is not locked yet, so there is no current version", "Name a version, or run packdex install")
		}
		version = locked.Version
		if source == model.GitHub {
			version = locked.File().Tag
		}
	}
	*field = version
	before := pack.Lock
	sync := func() ([]model.Warning, error) {
		if err := pack.setEntry(t, key, e); err != nil {
			return nil, err
		}
		if remove && inLock && requested {
			// Releasing a pin must not move the file, so the lock learns the new
			// request without resolving again.
			entry := locked
			request := e.Request
			entry.Request = &request
			entries := copyEntries(pack.Lock)
			entries.Entries[key] = entry
			pack.Lock = entries
		}
		return d.Sync(ctx, pack, nil, false)
	}
	more, err := sync()
	if current && source != model.GitHub {
		// Two files may share a version number; the file ID cannot.
		if code := model.CodeOf(err); err != nil && (code == model.CodeAmbiguous || code == model.CodeNoVersion) {
			e.Pin = locked.File().FileID
			more, err = sync()
		}
	}
	warnings = append(warnings, more...)
	if err != nil {
		return out, warnings, err
	}
	if err := pack.Save(); err != nil {
		return out, warnings, err
	}
	out.Pin, out.Version, out.Changes = *field, pack.Lock.Entries[key].Version, diffLocks(before, pack.Lock)
	return out, warnings, nil
}

// PinChoices lists the entries that pin can hold, or with remove the ones that
// are pinned. Single files are always exact, so they are not among them.
func (d *Deps) PinChoices(dir string, remove bool) ([]ListEntry, error) {
	res, _, err := d.List(ListRequest{WorkDir: dir, Side: "", Type: ""})
	if err != nil {
		return nil, err
	}
	pack, err := d.openFrom(dir)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(res.Entries, func(e ListEntry) bool {
		if e.Source == model.URL || e.Source == model.Local {
			return true
		}
		if !remove {
			return !e.Locked
		}
		rule, _, _ := pack.Manifest.Find(e.Key)
		return rule.Pin == "" && (e.Source != model.GitHub || rule.Tag == "")
	}), nil
}
