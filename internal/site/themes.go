package site

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/rigerc/packdex/internal/model"
)

const (
	maxThemes = 7
	maxStops  = 8
	// A theme needs this many mods, and this many of them must be worth showing.
	minTheme = 3
	minStops = 2
	// More mods of one series, such as YUNG's, come after the other mods.
	maxSeries = 2

	categoryUtility = "utility"
)

// supports reports whether a category is of mods that support a pack instead of
// defining it. Utility is not one: Create is in it too.
func supports(category string) bool {
	return category == categoryLibrary || category == "management" || category == "optimization"
}

// plain reports whether every pack has a category, so that it says little about
// playing it.
func plain(category string) bool { return supports(category) || category == categoryUtility }

// Theme is a category that says what a pack is about.
type Theme struct {
	Category string
	Count    int // all mods in the category, also those that are not in Mods
	// Mods define the theme, as positions in the list of projects, the best known
	// first.
	Mods []int
}

// MapThemes picks the biggest themes of a pack and the mods that define each.
func MapThemes(projects []Project, needs Needs) []Theme {
	counts := map[string]int{}
	for _, p := range projects {
		if p.Type != model.TypeMod {
			continue
		}
		for _, category := range p.Categories {
			if !plain(category) {
				counts[category]++
			}
		}
	}
	categories := slices.SortedFunc(maps.Keys(counts), func(a, b string) int {
		return cmp.Or(cmp.Compare(counts[b], counts[a]), cmp.Compare(a, b))
	})
	defining := definingMods(projects, needs)
	var out []Theme
	for _, category := range categories {
		mods := slices.DeleteFunc(slices.Clone(defining), func(mod int) bool {
			return !slices.Contains(projects[mod].Categories, category)
		})
		if counts[category] < minTheme || len(mods) < minStops {
			continue
		}
		mods = spreadSeries(projects, mods)
		out = append(out, Theme{Category: category, Count: counts[category], Mods: mods[:min(len(mods), maxStops)]})
	}
	return out[:min(len(out), maxThemes)]
}

// definingMods lists the mods that change the game: first those that others are
// built on, then the most downloaded, utilities last. Mods for the client only
// change how the game looks and not what it is about, so they are left out.
func definingMods(projects []Project, needs Needs) []int {
	var out []int
	for _, mod := range slices.Sorted(maps.Keys(needs.Mods)) {
		if p := projects[mod]; p.Side != model.SideClient && !slices.ContainsFunc(p.Categories, supports) {
			out = append(out, mod)
		}
	}
	// base is 0 for a mod that others are not built on.
	base := func(mod int) int {
		if n := needs.Mods[mod].Dependents; n >= minDependents {
			return n
		}
		return 0
	}
	late := func(mod int) bool {
		return base(mod) == 0 && slices.Contains(projects[mod].Categories, categoryUtility)
	}
	slices.SortStableFunc(out, func(a, b int) int {
		return cmp.Or(cmp.Compare(base(b), base(a)), compareBool(late(a), late(b)),
			cmp.Compare(projects[b].Downloads, projects[a].Downloads), compareNames(projects[a].Name, projects[b].Name))
	})
	return out
}

func spreadSeries(projects []Project, mods []int) []int {
	seen := map[string]int{}
	var first, later []int
	for _, mod := range mods {
		series, _, _ := strings.Cut(sortName(projects[mod].Name), " ")
		series = strings.TrimRight(series, ":")
		seen[series]++
		if seen[series] <= maxSeries {
			first = append(first, mod)
		} else {
			later = append(later, mod)
		}
	}
	return append(first, later...)
}
