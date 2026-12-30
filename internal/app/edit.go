package app

import (
	"maps"
	"slices"

	"github.com/rigerc/packdex/internal/catalog"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
)

// Actions of a Change.
const (
	ActionAdded   = "added"
	ActionRemoved = "removed"
	ActionUpdated = "updated"
	ActionPaired  = "pairing" // same file, different pairing
)

// Change is one difference between the old and the new lock.
type Change struct {
	Key     string        `json:"key"`
	Name    string        `json:"name"`
	Type    model.Type    `json:"type"`
	Action  string        `json:"action"`
	From    string        `json:"from,omitempty"`
	To      string        `json:"to,omitempty"`
	Source  model.Source  `json:"source"`
	Pairing model.Pairing `json:"pairing"`
	// Dependency is set when the entry was not asked for.
	Dependency bool `json:"dependency,omitempty"`
	// NeededBy names what brought in an added dependency.
	NeededBy []string `json:"needed_by,omitempty"`
}

// diffLocks lists what changed, sorted by key.
func diffLocks(before, after *lock.Lock) []Change {
	keys := slices.Concat(slices.Collect(maps.Keys(before.Entries)), slices.Collect(maps.Keys(after.Entries)))
	slices.Sort(keys)
	out := []Change{}
	for _, key := range slices.Compact(keys) {
		was, had := before.Entries[key]
		now, has := after.Entries[key]
		e := now
		if !has {
			e = was
		}
		c := Change{
			Key: key, Name: e.Name, Type: e.Type, Action: ActionUpdated, From: was.Version, To: now.Version,
			Source: e.Source, Pairing: e.Pairing, Dependency: e.Request == nil, NeededBy: nil,
		}
		switch {
		case !had:
			c.Action = ActionAdded
			if c.Dependency {
				c.NeededBy = dependents(after, key)
			}
		case !has:
			c.Action = ActionRemoved
		case !sameFile(was, now):
		case was.Pairing != now.Pairing:
			c.Action = ActionPaired
		default:
			continue
		}
		out = append(out, c)
	}
	return out
}

func sameFile(a, b lock.Entry) bool {
	x, y := a.File(), b.File()
	return a.Source == b.Source && x.FileID == y.FileID && x.Filename == y.Filename && x.Hashes.SHA512 == y.Hashes.SHA512
}

// openFrom opens the pack that dir is in.
func openFrom(dir string) (*Pack, error) {
	root, err := FindPack(dir)
	if err != nil {
		return nil, err
	}
	return OpenPack(root)
}

// setEntry edits packdex.toml in memory.
func (p *Pack) setEntry(t model.Type, key string, e manifest.Entry) error {
	src, err := manifest.SetEntry(p.Source, t, key, e)
	if err != nil {
		return err
	}
	return p.setSource(src)
}

func (p *Pack) deleteEntry(t model.Type, key string) error {
	src, err := manifest.DeleteEntry(p.Source, t, key)
	if err != nil {
		return err
	}
	return p.setSource(src)
}

func (p *Pack) setSource(src []byte) error {
	m, err := manifest.Parse(src)
	if err != nil {
		return err
	}
	p.Source, p.Manifest = src, m
	return nil
}

// identityOf is what the lock knows about an entry's identity.
func identityOf(key string, e lock.Entry) catalog.Identity {
	return catalog.Identity{
		ModDexID: e.ModDexID, ModrinthID: e.Files[model.Modrinth].ProjectID,
		CurseForgeID: e.Files[model.CurseForge].ProjectID, Slug: key, Name: e.Name, Type: e.Type,
	}
}

func unknownKey(key string) error {
	return &model.Error{Code: model.CodeNotFound, Message: key + " is not in the pack", Hint: "Check the key in packdex.toml", Entries: []string{key}, Err: nil}
}

func usage(message, hint string) error {
	return &model.Error{Code: model.CodeUsage, Message: message, Hint: hint, Entries: nil, Err: nil}
}

// dependents lists the entries that need key directly.
func dependents(l *lock.Lock, key string) []string {
	var out []string
	for _, k := range slices.Sorted(maps.Keys(l.Entries)) {
		if slices.Contains(l.Entries[k].Dependencies, key) {
			out = append(out, k)
		}
	}
	return out
}

// copyEntries returns l with its own entry map, so the original stays intact.
func copyEntries(l *lock.Lock) *lock.Lock {
	out := *l
	out.Entries = maps.Clone(l.Entries)
	return &out
}
