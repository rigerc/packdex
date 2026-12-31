package app

import (
	"context"
	"slices"

	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
)

// EditEntryRequest changes how packdex.toml treats one entry. nil leaves a
// field alone; an empty Side or Channel takes the setting out again.
type EditEntryRequest struct {
	WorkDir  string
	Key      string
	Side     *model.Side
	Optional *bool
	Channel  *model.Channel
}

// EditEntryResult is what an entry is like after EditEntry. Changes is what a
// new channel did to the lock.
type EditEntryResult struct {
	Key      string        `json:"key"`
	Side     model.Side    `json:"side,omitempty"`
	Optional bool          `json:"optional"`
	Channel  model.Channel `json:"channel,omitempty"`
	Changed  bool          `json:"changed"`
	Changes  []Change      `json:"changes"`
}

// EditEntry sets the side, optional and channel of an entry that packdex.toml
// names, leaving the rest of the file as it is. A side or optional does not
// touch the lock; a channel resolves the entry again.
func (d *Deps) EditEntry(ctx context.Context, q EditEntryRequest) (EditEntryResult, []model.Warning, error) {
	out := EditEntryResult{Key: q.Key, Changes: []Change{}}
	if q.Side == nil && q.Optional == nil && q.Channel == nil {
		return out, nil, usage("nothing to change", "Give a side, optional or a channel")
	}
	if q.Side != nil && !slices.Contains([]model.Side{"", model.SideBoth, model.SideClient, model.SideServer}, *q.Side) {
		return out, nil, usage("the side must be both, client or server", "")
	}
	if q.Channel != nil && !slices.Contains([]model.Channel{"", model.ChannelRelease, model.ChannelBeta, model.ChannelAlpha}, *q.Channel) {
		return out, nil, usage("the channel must be release, beta or alpha", "")
	}
	pack, err := d.openFrom(q.WorkDir)
	if err != nil {
		return out, nil, err
	}
	e, t, ok := pack.Manifest.Find(q.Key)
	if !ok {
		if _, locked := pack.Lock.Entries[q.Key]; locked {
			return out, nil, usage(q.Key+" is only a dependency and has no settings of its own", "Add it to the pack first")
		}
		return out, nil, unknownKey(q.Key)
	}
	before := e
	if q.Side != nil {
		e.Side = *q.Side
	}
	if q.Optional != nil {
		e.Optional = *q.Optional
		if !e.Optional {
			e.Default = nil
		}
	}
	if q.Channel != nil {
		e.Channel = *q.Channel
	}
	out.Side, out.Optional, out.Channel = e.Side, e.Optional, e.Channel
	if equalEntry(before, e) {
		return out, nil, nil
	}
	lockBefore := pack.Lock
	if err := pack.setEntry(t, q.Key, e); err != nil {
		return out, nil, err
	}
	out.Changed = true
	if before.Channel == e.Channel || !pack.HasLock {
		return out, nil, pack.saveManifest()
	}
	warnings, err := d.Sync(ctx, pack, []string{q.Key}, false)
	if err != nil {
		return out, warnings, err
	}
	if err := pack.Save(); err != nil {
		return out, warnings, err
	}
	out.Changes = diffLocks(lockBefore, pack.Lock)
	return out, warnings, nil
}

func equalEntry(a, b manifest.Entry) bool {
	return a.Equal(b.Request) && a.Side == b.Side && a.Optional == b.Optional &&
		boolPtrEqual(a.Default, b.Default) && boolPtrEqual(a.Redistribute, b.Redistribute)
}

func boolPtrEqual(a, b *bool) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

// EditPackRequest changes the name, version and summary of a pack. nil leaves a
// field alone; an empty Summary takes it out.
type EditPackRequest struct {
	WorkDir                string
	Name, Version, Summary *string
}

// EditPackResult is the pack after EditPack.
type EditPackResult struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Summary string `json:"summary,omitempty"`
	Changed bool   `json:"changed"`
}

// EditPack changes the name, version and summary in packdex.toml, leaving the
// rest of the file as it is. The lock does not depend on them.
func (d *Deps) EditPack(q EditPackRequest) (EditPackResult, error) {
	if q.Name == nil && q.Version == nil && q.Summary == nil {
		return EditPackResult{}, usage("nothing to change", "Give a name, version or summary")
	}
	pack, err := d.openFrom(q.WorkDir)
	if err != nil {
		return EditPackResult{}, err
	}
	src, err := manifest.SetPack(pack.Source, manifest.PackFields{Name: q.Name, Version: q.Version, Summary: q.Summary})
	if err != nil {
		return EditPackResult{}, err
	}
	out := EditPackResult{}
	if string(src) != string(pack.Source) {
		if err := pack.setSource(src); err != nil {
			return out, err
		}
		out.Changed = true
	}
	m := pack.Manifest
	out.Name, out.Version, out.Summary = m.Name, m.Version, m.Summary
	if !out.Changed {
		return out, nil
	}
	return out, pack.saveManifest()
}
