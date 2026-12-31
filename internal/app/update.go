package app

import (
	"context"
	"maps"
	"slices"

	"github.com/rigerc/packdex/internal/model"
)

// Skipped is an entry update left alone on purpose.
type Skipped struct {
	Key    string `json:"key"`
	Reason string `json:"reason"`
}

// UpdateResult is the data of packdex update. With Check, Changes is what an
// update would do.
type UpdateResult struct {
	Check   bool      `json:"check"`
	Changes []Change  `json:"changes"`
	Skipped []Skipped `json:"skipped"`
}

// Update moves the named entries, or all, to their newest versions. force
// accepts unmet requirements and declared incompatibilities.
func (d *Deps) Update(ctx context.Context, dir string, keys []string, check, force bool) (UpdateResult, []model.Warning, error) {
	out := UpdateResult{Check: check, Changes: []Change{}, Skipped: []Skipped{}}
	pack, err := d.openFrom(dir)
	if err != nil {
		return out, nil, err
	}
	for _, key := range keys {
		_, _, inManifest := pack.Manifest.Find(key)
		if _, ok := pack.Lock.Entries[key]; !ok && !inManifest {
			return out, nil, unknownKey(key)
		}
	}
	if len(keys) == 0 {
		keys = slices.Sorted(maps.Keys(pack.Lock.Entries))
	}
	var todo, pinned []string
	for _, key := range keys {
		e, _, _ := pack.Manifest.Find(key)
		switch {
		case e.Pin != "":
			out.Skipped = append(out.Skipped, Skipped{Key: key, Reason: "pinned to " + e.Pin})
			pinned = append(pinned, key)
		case e.Tag != "":
			out.Skipped = append(out.Skipped, Skipped{Key: key, Reason: "pinned to tag " + e.Tag})
		default:
			todo = append(todo, key)
		}
	}
	before := pack.Lock
	warnings, err := d.Sync(ctx, pack, todo, force)
	if err != nil {
		return out, warnings, err
	}
	// A pinned file stays, but its missing counterpart is looked up again.
	for _, key := range pinned {
		if e, ok := pack.Lock.Entries[key]; ok && e.Pairing == model.PairPending {
			if pack.Lock.Entries[key], err = d.pairEntry(ctx, pack, e); err != nil {
				return out, warnings, err
			}
		}
	}
	out.Changes = diffLocks(before, pack.Lock)
	if !check {
		return out, warnings, pack.Save()
	}
	var found []string
	for _, c := range out.Changes {
		if c.Action != ActionPaired { // a new pairing alone is not an update
			found = append(found, c.Key)
		}
	}
	if len(found) > 0 {
		return out, warnings, &model.Error{Code: model.CodeUpdatesFound, Message: "updates are available", Hint: "Run packdex update", Entries: found, Err: nil}
	}
	return out, warnings, nil
}
