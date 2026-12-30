package site

import (
	"cmp"
	"maps"
	"slices"

	"github.com/rigerc/packdex/internal/model"
)

const (
	// minDependents is how many other mods must need a mod to give it a line.
	minDependents = 3
	maxNeedLines  = 14

	categoryLibrary = "library"
	// noLine is the Group of a mod that needs none of the mods with a line.
	noLine = -1
)

// Need says how one mod depends on the others. Mods are positions in the list of
// projects.
type Need struct {
	Dependents int   // mods that need this one, directly or through another
	Direct     []int // sorted
	Indirect   []int // needed only through another mod, sorted
	// Group is the mod with a line that this one is listed under, or noLine. A mod
	// with a line is listed under its own.
	Group int
}

// Needs groups the mods of a pack by the mods that they cannot run without.
type Needs struct {
	Mods  map[int]Need
	Lines []int // the mods that enough others need, the most needed first
}

// MapNeeds groups the mods in projects. Resource packs and shaders are ignored.
func MapNeeds(projects []Project) Needs {
	direct := map[int][]int{}
	for at, p := range projects {
		if p.Type != model.TypeMod {
			continue
		}
		direct[at] = slices.DeleteFunc(slices.Clone(p.Needs), func(need int) bool {
			return need == at || projects[need].Type != model.TypeMod
		})
	}
	all := make(map[int]map[int]bool, len(direct))
	dependents := map[int]int{}
	for mod := range direct {
		all[mod] = follow(mod, direct)
		for need := range all[mod] {
			dependents[need]++
		}
	}
	popular := func(a, b int) int {
		return cmp.Or(cmp.Compare(dependents[b], dependents[a]), compareNames(projects[a].Name, projects[b].Name), cmp.Compare(a, b))
	}
	library := func(mod int) bool { return slices.Contains(projects[mod].Categories, categoryLibrary) }

	mods := slices.Sorted(maps.Keys(direct))
	lines := slices.DeleteFunc(slices.Clone(mods), func(mod int) bool { return dependents[mod] < minDependents })
	// Real mods come before libraries, so that a config library does not push out
	// a mod that players know.
	slices.SortFunc(lines, func(a, b int) int { return cmp.Or(compareBool(library(a), library(b)), popular(a, b)) })
	lines = lines[:min(len(lines), maxNeedLines)]
	slices.SortFunc(lines, popular)

	out := Needs{Mods: make(map[int]Need, len(mods)), Lines: lines}
	for _, mod := range mods {
		indirect := maps.Clone(all[mod])
		for _, need := range direct[mod] {
			delete(indirect, need)
		}
		out.Mods[mod] = Need{
			Dependents: dependents[mod], Direct: direct[mod], Indirect: slices.Sorted(maps.Keys(indirect)),
			Group: nearestLine(mod, lines, all, library),
		}
	}
	return out
}

// nearestLine picks the line to list mod under. lines has the most needed first,
// and so decides between lines that are equally near.
func nearestLine(mod int, lines []int, all map[int]map[int]bool, library func(int) bool) int {
	if slices.Contains(lines, mod) {
		return mod
	}
	reached := slices.DeleteFunc(slices.Clone(lines), func(line int) bool { return !all[mod][line] })
	if slices.ContainsFunc(reached, func(line int) bool { return !library(line) }) {
		reached = slices.DeleteFunc(reached, library)
	}
	for _, line := range reached {
		// Another line that itself needs this one is nearer, unless they need each
		// other.
		if !slices.ContainsFunc(reached, func(other int) bool { return all[other][line] && !all[line][other] }) {
			return line
		}
	}
	return noLine
}

// follow finds everything a mod needs. Mods that need each other do not end up
// needing themselves.
func follow(start int, direct map[int][]int) map[int]bool {
	found := map[int]bool{}
	waiting := slices.Clone(direct[start])
	for len(waiting) > 0 {
		mod := waiting[len(waiting)-1]
		waiting = waiting[:len(waiting)-1]
		if !found[mod] {
			found[mod] = true
			waiting = append(waiting, direct[mod]...)
		}
	}
	delete(found, start)
	return found
}

// compareBool puts false first.
func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case b:
		return -1
	default:
		return 1
	}
}
