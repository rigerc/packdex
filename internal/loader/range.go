package loader

import (
	"maps"
	"slices"
	"strings"

	"github.com/rigerc/packdex/internal/model"
)

// Unmet is one dependency of a jar that the pack does not meet, or whose
// ranges cannot be read.
type Unmet struct {
	ID         string   // minecraft, or a mod ID that stands for the loader
	Name       string   // what ID means for a person
	Have       string   // the pack's version of it
	Ranges     []string // readable ranges that the pack is outside of
	Unreadable []string // ranges that say nothing checkable
}

// Checks reports whether a mod ID is one that CheckRequirements knows: the game
// or the loader. It is false for the IDs of other loaders.
func Checks(name, id string) bool {
	l, ok := ByName(name)
	return ok && versionedName(l, id) != ""
}

// versionedName is the name to show for the game or the loader, or "" for
// another mod ID.
func versionedName(l ModRules, id string) string {
	if id == "minecraft" {
		return "Minecraft"
	}
	return l.VersionedMods()[id]
}

// CheckRequirements compares the version ranges a jar declares, keyed by mod
// ID, with the pack's versions. Every range must hold. Requirements on other
// mods are skipped. Only IDs with a problem are returned, sorted. Nothing can be
// told for an unknown loader.
func CheckRequirements(minecraft string, pack model.Loader, requirements map[string][]model.Requirement) []Unmet {
	l, ok := ByName(pack.Name)
	if !ok {
		return nil
	}
	var out []Unmet
	for _, id := range slices.Sorted(maps.Keys(requirements)) {
		name := versionedName(l, id)
		if name == "" {
			continue
		}
		u := Unmet{ID: id, Name: name, Have: pack.Version, Ranges: nil, Unreadable: nil}
		if id == "minecraft" {
			u.Have = minecraft
		}
		alias := l.Alias(minecraft, id)
		for _, r := range requirements[id] {
			rng := r.Range
			if rng == "" {
				continue
			}
			ok, readable := l.Satisfies(u.Have, rng)
			if !ok && readable && alias != "" {
				ok, _ = l.Satisfies(alias, rng)
			}
			switch {
			case !readable:
				u.Unreadable = append(u.Unreadable, rng)
			case !ok:
				u.Ranges = append(u.Ranges, rng)
			}
		}
		if len(u.Ranges)+len(u.Unreadable) > 0 {
			out = append(out, u)
		}
	}
	return out
}

// Satisfies reports whether version is inside a Maven version range, the
// form mod jars use: "[21.1.0,)", "[21,)", "[1.0,2.0]". Several ranges
// separated by commas are alternatives; any of them matching is enough. As in
// Maven, a version without brackets is only a recommendation that every
// version satisfies. readable is false for a range that cannot be parsed,
// which says nothing about the version.
func Satisfies(version, rng string) (ok, readable bool) {
	return satisfies(version, rng, compareVersionText)
}

// ModSatisfies is Satisfies for the versions of mods, which mod authors choose
// freely. They are ordered as Maven does, which is what the loader uses.
func ModSatisfies(version, rng string) (ok, readable bool) {
	return satisfies(version, rng, func(a, b string) (int, bool) { return CompareModVersions(a, b), true })
}

type comparer func(a, b string) (order int, readable bool)

func satisfies(version, rng string, compare comparer) (ok, readable bool) {
	rng = strings.TrimSpace(rng)
	if rng == "" {
		return false, false
	}
	if rng[0] != '[' && rng[0] != '(' {
		return true, true
	}
	for _, set := range splitRanges(rng) {
		inside, parsed := satisfiesOne(version, strings.TrimSpace(set), compare)
		if !parsed {
			return false, false
		}
		ok = ok || inside
	}
	return ok, true
}

// splitRanges splits a range list at the commas that separate sets, not at
// the ones inside a set: "[1.0,2.0),[3.0,)" is two sets.
func splitRanges(rng string) []string {
	var out []string
	depth := 0
	start := 0
	for i := 0; i < len(rng); i++ {
		switch rng[i] {
		case '[', '(':
			depth++
		case ']', ')':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, rng[start:i])
				start = i + 1
			}
		}
	}
	out = append(out, rng[start:])
	return out
}

// satisfiesOne reports whether version matches one set: "[a,b]", "(a,b)",
// either end empty for unbounded, or "[a]" for exactly a.
func satisfiesOne(version, set string, compare comparer) (ok, readable bool) {
	if len(set) < 2 || set[0] != '[' && set[0] != '(' {
		return false, false
	}
	closing := set[len(set)-1]
	if closing != ']' && closing != ')' {
		return false, false
	}
	low, high, found := strings.Cut(set[1:len(set)-1], ",")
	if !found {
		order, parsed := compare(version, strings.TrimSpace(low))
		return parsed && order == 0, parsed
	}
	low, high = strings.TrimSpace(low), strings.TrimSpace(high)
	ok = true
	if low != "" {
		order, parsed := compare(version, low)
		if !parsed {
			return false, false
		}
		ok = order > 0 || order == 0 && set[0] == '['
	}
	if high != "" {
		order, parsed := compare(version, high)
		if !parsed {
			return false, false
		}
		ok = ok && (order < 0 || order == 0 && closing == ']')
	}
	return ok, true
}

// compareVersionText compares two versions by their numeric components,
// missing components counting as zero. Suffixes are cut off first. Versions
// that cannot be parsed are uncomparable.
func compareVersionText(a, b string) (int, bool) {
	x, okA := parseComponents(beforeSuffix(a))
	y, okB := parseComponents(beforeSuffix(b))
	if !okA || !okB {
		return 0, false
	}
	return compareVersion(version{components: x}, version{components: y}), true
}

// beforeSuffix cuts a "-beta" or "+..." suffix off a version text. A range
// bound may also carry the crossover's forge prefix, which names the
// Minecraft version, not the loader version: [1.20.1-47.1.110,) is about
// 47.1.110, so the prefix must go before the components are compared.
func beforeSuffix(text string) string {
	if rest, ok := strings.CutPrefix(text, crossover+"-"); ok {
		text = rest
	}
	if cut := strings.IndexAny(text, "-+"); cut >= 0 {
		return text[:cut]
	}
	return text
}
