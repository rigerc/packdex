package app

import (
	"context"
	"strings"

	"github.com/rigerc/packdex/internal/model"
)

// Kept is an entry that was removed from packdex.toml but stays in the lock.
type Kept struct {
	Key      string   `json:"key"`
	NeededBy []string `json:"needed_by"`
}

// RemoveResult is the data of packdex rm.
type RemoveResult struct {
	Removed []string `json:"removed"` // entries gone from the lock, orphans included
	Kept    []Kept   `json:"kept"`
	Changes []Change `json:"changes"`
}

// Remove takes entries out of the pack, with the dependencies nothing else needs.
func (d *Deps) Remove(ctx context.Context, dir string, keys []string) (RemoveResult, []model.Warning, error) {
	out := RemoveResult{Removed: []string{}, Kept: []Kept{}, Changes: []Change{}}
	pack, err := d.openFrom(dir)
	if err != nil {
		return out, nil, err
	}
	before := pack.Lock
	done := map[string]bool{}
	for _, key := range keys {
		if done[key] {
			continue
		}
		done[key] = true
		_, t, ok := pack.Manifest.Find(key)
		if !ok {
			if needers := dependents(pack.Lock, key); len(needers) > 0 {
				return out, nil, &model.Error{
					Code: model.CodeConflict, Message: key + " is only a dependency, needed by " + strings.Join(needers, ", "),
					Hint: "Remove what needs it", Entries: needers, Err: nil,
				}
			}
			return out, nil, unknownKey(key)
		}
		if err := pack.deleteEntry(t, key); err != nil {
			return out, nil, err
		}
	}
	// Removing an entry must not need the key that the others wait for.
	waiting := d.waiting(pack)
	warnings, _, err := d.sync(ctx, pack, nil, false, waiting)
	if err != nil {
		return out, warnings, err
	}
	if len(waiting) > 0 {
		warnings = append(warnings, model.Warning{
			Code: model.CodeKeyMissing, Entries: waiting,
			Message: "still not locked, which needs a CurseForge API key: " + strings.Join(waiting, ", "),
		})
	}
	if err := pack.Save(); err != nil {
		return out, warnings, err
	}
	out.Changes = diffLocks(before, pack.Lock)
	for _, c := range out.Changes {
		if c.Action == ActionRemoved {
			out.Removed = append(out.Removed, c.Key)
		}
	}
	for _, key := range keys {
		if _, ok := pack.Lock.Entries[key]; ok && done[key] {
			done[key] = false
			out.Kept = append(out.Kept, Kept{Key: key, NeededBy: dependents(pack.Lock, key)})
		}
	}
	return out, warnings, nil
}
