// Package resolve chooses versions, follows dependencies and pairs platform
// files (SPEC section 5). It has no network code of its own: everything remote
// is reached through platform.Platform, small interfaces and callbacks.
package resolve

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

// WarnUnstable reports a dependency that only exists as a beta or alpha.
const WarnUnstable model.Code = "unstable_dependency"

// Rule selects one release (SPEC section 5.1).
type Rule struct {
	Minecraft string
	Loader    string
	Type      model.Type    // "" means mod
	Channel   model.Channel // "" means release
	Pin       string        // version number, Modrinth version ID or CurseForge file ID
}

type loaderRule struct {
	loader    string
	minecraft string   // "" matches every version
	accepts   []string // file loader tags, most preferred first
}

// loaderRules is the only place that knows about loaders. The first match wins.
func loaderRules() []loaderRule {
	return []loaderRule{
		// Mods for 1.20.1 are often tagged only "forge".
		{loader: model.LoaderNeoForge, minecraft: "1.20.1", accepts: []string{model.LoaderNeoForge, "forge"}},
		{loader: model.LoaderNeoForge, minecraft: "", accepts: []string{model.LoaderNeoForge}},
	}
}

func acceptedLoaders(loader, minecraft string) []string {
	for _, r := range loaderRules() {
		if r.loader == loader && (r.minecraft == "" || r.minecraft == minecraft) {
			return r.accepts
		}
	}
	if loader == "" {
		return nil
	}
	return []string{loader}
}

// FilterFor is the platform filter for a pack. Resource packs and shaders are
// filtered by Minecraft version only.
func FilterFor(t model.Type, minecraft, loader string) platform.Filter {
	f := platform.Filter{Minecraft: minecraft, Loaders: nil}
	if t == model.TypeMod || t == "" {
		f.Loaders = acceptedLoaders(loader, minecraft)
	}
	return f
}

// loaderTier ranks a release's loader tags; lower is better, -1 is unusable.
func loaderTier(r platform.Release, accepts []string) int {
	if len(accepts) == 0 {
		return 0
	}
	for i, l := range accepts {
		if slices.ContainsFunc(r.Loaders, func(s string) bool { return strings.EqualFold(s, l) }) {
			return i
		}
	}
	return -1
}

// ChooseRelease applies SPEC section 5.1 to one project's releases. With no
// match it returns CodeNoVersion listing what exists; a pin that matches several
// files is CodeAmbiguous.
func ChooseRelease(rs []platform.Release, rule Rule) (platform.Release, error) {
	accepts := FilterFor(rule.Type, rule.Minecraft, rule.Loader).Loaders
	var fit, left []platform.Release
	for _, r := range rs {
		if (rule.Minecraft == "" || slices.Contains(r.Minecraft, rule.Minecraft)) && loaderTier(r, accepts) >= 0 {
			fit = append(fit, r)
		}
	}
	for _, r := range fit {
		switch {
		case rule.Pin != "":
			if r.Version == rule.Pin || r.File.FileID == rule.Pin {
				left = append(left, r)
			}
		case rule.Channel.Allows(r.Channel):
			left = append(left, r)
		}
	}
	if len(left) == 0 {
		return platform.Release{}, noVersion(rs, fit, rule)
	}
	slices.SortStableFunc(left, func(a, b platform.Release) int {
		return cmp.Or(
			cmp.Compare(loaderTier(a, accepts), loaderTier(b, accepts)),
			b.Published.Compare(a.Published),
			compareID(b.File.FileID, a.File.FileID),
		)
	})
	if rule.Pin != "" && len(left) > 1 {
		return platform.Release{}, &model.Error{
			Code:    model.CodeAmbiguous,
			Message: fmt.Sprintf("pin %q matches %d files: %s", rule.Pin, len(left), describe(left)),
			Hint:    "Pin one of the listed IDs instead",
			Entries: nil,
			Err:     nil,
		}
	}
	return left[0], nil
}

// compareID compares numerically when both IDs are numbers.
func compareID(a, b string) int {
	x, errA := strconv.ParseUint(a, 10, 64)
	y, errB := strconv.ParseUint(b, 10, 64)
	if errA == nil && errB == nil {
		return cmp.Compare(x, y)
	}
	return cmp.Compare(a, b)
}

const listed = 5

func describe(rs []platform.Release) string {
	var parts []string
	for i, r := range rs {
		if i == listed {
			parts = append(parts, fmt.Sprintf("and %d more", len(rs)-listed))
			break
		}
		parts = append(parts, fmt.Sprintf("%s (id %s, %s, %s)", r.Version, r.File.FileID, cmp.Or(r.Channel, model.ChannelRelease), strings.Join(r.Loaders, "/")))
	}
	return strings.Join(parts, ", ")
}

func noVersion(all, fit []platform.Release, rule Rule) error {
	want := "Minecraft " + rule.Minecraft
	if rule.Type == model.TypeMod || rule.Type == "" {
		want += " " + rule.Loader
	}
	e := &model.Error{Code: model.CodeNoVersion, Message: "", Hint: "", Entries: nil, Err: nil}
	newest := func(rs []platform.Release) []platform.Release {
		rs = slices.Clone(rs)
		slices.SortStableFunc(rs, func(a, b platform.Release) int { return b.Published.Compare(a.Published) })
		return rs
	}
	switch {
	case len(fit) > 0 && rule.Pin != "":
		e.Message = fmt.Sprintf("no file for %s matches pin %q; available: %s", want, rule.Pin, describe(newest(fit)))
		e.Hint = "Change or remove the pin"
	case len(fit) > 0:
		e.Message = fmt.Sprintf("no %s file for %s; available: %s", cmp.Or(rule.Channel, model.ChannelRelease), want, describe(newest(fit)))
		e.Hint = "Allow a less stable channel or pin a version"
	case len(all) > 0:
		e.Message = fmt.Sprintf("no file for %s; available: %s", want, nearby(all, rule.Minecraft))
		e.Hint = "Choose another source or remove the entry"
	default:
		e.Message = "no file for " + want
		e.Hint = "Choose another source or remove the entry"
	}
	return e
}

// nearby lists the Minecraft versions closest to want, with their loaders.
func nearby(rs []platform.Release, want string) string {
	loaders := map[string][]string{}
	for _, r := range rs {
		for _, v := range r.Minecraft {
			for _, l := range r.Loaders {
				if !slices.Contains(loaders[v], l) {
					loaders[v] = append(loaders[v], l)
				}
			}
			if _, ok := loaders[v]; !ok {
				loaders[v] = nil
			}
		}
	}
	target := versionNumber(want)
	distance := func(v string) int { return max(versionNumber(v)-target, target-versionNumber(v)) }
	versions := make([]string, 0, len(loaders))
	for v := range loaders {
		versions = append(versions, v)
	}
	slices.SortFunc(versions, func(a, b string) int {
		return cmp.Or(cmp.Compare(distance(a), distance(b)), cmp.Compare(a, b))
	})
	var parts []string
	for _, v := range versions[:min(listed, len(versions))] {
		slices.Sort(loaders[v])
		if len(loaders[v]) == 0 {
			parts = append(parts, v)
			continue
		}
		parts = append(parts, v+" ("+strings.Join(loaders[v], ", ")+")")
	}
	return strings.Join(parts, ", ")
}

// versionNumber orders Minecraft versions well enough to find neighbours.
func versionNumber(v string) int {
	n := 0
	parts := strings.Split(v, ".")
	for i := range 3 {
		x := 0
		if i < len(parts) {
			x, _ = strconv.Atoi(parts[i])
		}
		n = n*1000 + x
	}
	return n
}
