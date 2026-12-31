package resolve

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/rigerc/packdex/internal/jar"
	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
)

// Codes of a ModProblem.
const (
	WarnModMissing model.Code = "mod_missing"
	WarnModVersion model.Code = "mod_version"
)

// ReadInto stores in an entry what its jar says, for a pack with that loader.
// Requirements that nothing can check are left out.
func ReadInto(e *lock.Entry, loaderName string, m jar.Metadata) {
	var provided []string
	if l, ok := loader.ByName(loaderName); ok {
		provided = l.ProvidedMods()
	}
	e.Mods, e.NestedMods, e.Requirements = nil, maps.Clone(m.Nested), nil
	if len(m.Mods) > 0 {
		e.Mods = maps.Clone(m.Mods)
	}
	for id, needs := range m.Requires {
		if slices.Contains(provided, id) {
			continue
		}
		// The game and the loader are always there; only their version matters.
		if needs = slices.DeleteFunc(slices.Clone(needs), func(r model.Requirement) bool { return loader.Checks(loaderName, id) && r.Range == "" }); len(needs) == 0 {
			continue
		}
		if e.Requirements == nil {
			e.Requirements = map[string][]model.Requirement{}
		}
		e.Requirements[id] = needs
	}
}

// ModProblem is a mod that an entry's jar requires and the pack does not have,
// or not in a version that it accepts.
type ModProblem struct {
	Key  string     // the entry that needs the mod
	Mod  string     // mod ID
	Code model.Code // WarnModMissing or WarnModVersion
	Side model.Side // where it fails
	Need string     // the ranges that do not hold; may be "" when missing
	Have string     // the version in the pack
	From string     // the entry that has it
	// Partly is set when the entry also runs on the other side, where it is fine.
	Partly bool
}

func (p ModProblem) String() string {
	text := fmt.Sprintf("%s needs the mod %q", p.Key, p.Mod)
	if p.Need != "" {
		text += " " + p.Need
	}
	if p.Partly {
		text += " on the " + string(p.Side)
	}
	if p.Code == WarnModMissing {
		return text + ", but nothing in the pack that starts on has it"
	}
	return text + fmt.Sprintf(", but the pack has %s (in %s)", p.Have, p.From)
}

// provider is an entry that brings a mod.
type provider struct {
	key, version string
}

// modCheck is what a lock provides on one side.
type modCheck struct {
	side    model.Side
	entries []string
	mods    map[string][]provider
	rules   loader.ModRules
	unread  bool // a jar was not read in full, so it may have any mod
}

// CheckMods lists what the jars in a lock require of each other and do not get,
// sorted by entry. As the jars know best what the loader will check, it does not
// look at what the platforms declare. m gives the settings of the entries and
// may be nil.
//
// Nothing is reported for a side with an unread jar, since that may nest what
// seems to be missing. unlisted says that the pack also ships jars that are not
// in the lock.
func CheckMods(l *lock.Lock, m *manifest.Manifest, unlisted bool) []ModProblem {
	var out []ModProblem
	rules, ok := loader.ByName(l.Loader.Name)
	if !ok {
		return nil
	}
	for _, side := range []model.Side{model.SideClient, model.SideServer} {
		c := newModCheck(l, m, side, rules)
		if c.unread || unlisted {
			continue
		}
		for _, p := range c.problems(l) {
			other := slices.IndexFunc(out, func(o ModProblem) bool {
				o.Side = p.Side
				return o == p
			})
			if other >= 0 {
				out[other].Side = model.SideBoth
				continue
			}
			out = append(out, p)
		}
	}
	for i, p := range out {
		out[i].Partly = p.Side != model.SideBoth && entrySide(l, m, p.Key) == model.SideBoth
	}
	slices.SortStableFunc(out, func(a, b ModProblem) int {
		return strings.Compare(a.Key+"\x00"+a.Mod, b.Key+"\x00"+b.Mod)
	})
	return out
}

// Unread lists the mods whose jars were not read in full.
func Unread(l *lock.Lock) []string {
	var out []string
	for _, k := range slices.Sorted(maps.Keys(l.Entries)) {
		if e := l.Entries[k]; e.Type == model.TypeMod && e.NestedMods == nil {
			out = append(out, k)
		}
	}
	return out
}

// Unlocked lists the mods of the manifest that the lock does not have. What
// they bring is unknown, so CheckMods needs unlisted while there are any.
func Unlocked(l *lock.Lock, m *manifest.Manifest) []string {
	var out []string
	for _, k := range slices.Sorted(maps.Keys(m.Mods)) {
		if _, ok := l.Entries[k]; !ok {
			out = append(out, k)
		}
	}
	return out
}

func settings(m *manifest.Manifest, key string) manifest.Entry {
	var e manifest.Entry
	if m != nil {
		e, _, _ = m.Find(key)
	}
	return e
}

func entrySide(l *lock.Lock, m *manifest.Manifest, key string) model.Side {
	return l.Entries[key].EffectiveSide(m, key)
}

func newModCheck(l *lock.Lock, m *manifest.Manifest, side model.Side, rules loader.ModRules) *modCheck {
	c := &modCheck{side: side, entries: nil, mods: map[string][]provider{}, rules: rules, unread: false}
	for _, k := range slices.Sorted(maps.Keys(l.Entries)) {
		e := l.Entries[k]
		on := entrySide(l, m, k)
		if e.Type != model.TypeMod || !settings(m, k).StartsOn() || on != model.SideBoth && on != side {
			continue
		}
		c.entries = append(c.entries, k)
		c.unread = c.unread || e.NestedMods == nil
		for _, mods := range []map[string]string{e.Mods, e.NestedMods} {
			for id, version := range mods {
				c.mods[id] = append(c.mods[id], provider{key: k, version: version})
			}
		}
	}
	return c
}

func (c *modCheck) problems(l *lock.Lock) []ModProblem {
	var out []ModProblem
	for _, k := range c.entries {
		e := l.Entries[k]
		var ignored []string
		if e.Request != nil {
			ignored = e.Request.IgnoreDependencies
		}
		for _, id := range slices.Sorted(maps.Keys(e.Requirements)) {
			if loader.Checks(l.Loader.Name, id) || slices.Contains(ignored, id) ||
				slices.ContainsFunc(c.mods[id], func(p provider) bool { return slices.Contains(ignored, p.key) }) {
				continue
			}
			if p, bad := c.check(id, e.Requirements[id]); bad {
				p.Key = k
				out = append(out, p)
			}
		}
	}
	return out
}

// check compares one requirement with the copy of the mod that the loader picks:
// the newest, or for some loaders any that will do.
func (c *modCheck) check(id string, needs []model.Requirement) (ModProblem, bool) {
	p := ModProblem{Key: "", Mod: id, Code: WarnModMissing, Side: c.side, Need: "", Have: "", From: "", Partly: false}
	needs = slices.DeleteFunc(slices.Clone(needs), func(r model.Requirement) bool { return !r.AppliesTo(c.side) })
	if len(needs) == 0 {
		return p, false
	}
	have := c.mods[id]
	fits := func(p provider) bool {
		return !slices.ContainsFunc(needs, func(r model.Requirement) bool {
			ok, readable := c.rules.ModSatisfies(p.version, r.Range)
			return r.Range != "" && readable && !ok
		})
	}
	if !c.rules.PicksNewest() && slices.ContainsFunc(have, fits) {
		return p, false
	}
	if len(have) > 0 {
		if slices.ContainsFunc(have, func(p provider) bool { return p.version == "" }) {
			return p, false // it may be any version
		}
		newest := slices.MaxFunc(have, func(a, b provider) int { return c.rules.CompareMods(a.version, b.version) })
		p.Code, p.Have, p.From = WarnModVersion, newest.version, newest.key
	}
	var unmet []string
	for _, r := range needs {
		if r.Range == "" {
			continue
		}
		ok, readable := c.rules.ModSatisfies(p.Have, r.Range)
		if len(have) == 0 || readable && !ok {
			unmet = append(unmet, r.Range)
		}
	}
	p.Need = strings.Join(slices.Compact(unmet), " and ")
	return p, len(have) == 0 || len(unmet) > 0
}

// NewModProblems leaves out of now what was already wrong before.
func NewModProblems(before, now []ModProblem) []ModProblem {
	return slices.DeleteFunc(slices.Clone(now), func(p ModProblem) bool {
		return slices.ContainsFunc(before, func(o ModProblem) bool {
			return o.Key == p.Key && o.Mod == p.Mod && o.Code == p.Code && (o.Side == p.Side || o.Side == model.SideBoth)
		})
	})
}
