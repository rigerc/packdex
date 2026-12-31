package app

import (
	"context"
	"slices"

	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/model"
)

// maxPaths keeps a tangled pack from printing without end.
const maxPaths = 100

// WhyResult is the data of packdex why. Each path starts at a requested entry
// and ends at Key.
type WhyResult struct {
	Key       string     `json:"key"`
	Requested bool       `json:"requested"`
	Paths     [][]string `json:"paths"`
}

// Why explains what needs key.
func (d *Deps) Why(_ context.Context, dir, key string) (WhyResult, []model.Warning, error) {
	out := WhyResult{Key: key, Requested: false, Paths: [][]string{}}
	pack, err := d.openFrom(dir)
	if err != nil {
		return out, nil, err
	}
	e, ok := pack.Lock.Entries[key]
	if !ok {
		if _, _, listed := pack.Manifest.Find(key); listed {
			return out, nil, pack.CheckLock()
		}
		return out, nil, unknownKey(key)
	}
	out.Requested = e.Request != nil
	out.Paths = paths(pack.Lock, []string{key}, out.Paths)
	return out, nil, nil
}

// paths walks dependents upwards from the head of tail until a requested entry.
func paths(l *lock.Lock, tail []string, found [][]string) [][]string {
	for _, parent := range dependents(l, tail[0]) {
		if len(found) >= maxPaths || slices.Contains(tail, parent) {
			continue
		}
		next := append([]string{parent}, tail...)
		if l.Entries[parent].Request != nil {
			found = append(found, next)
		} else {
			found = paths(l, next, found)
		}
	}
	return found
}
