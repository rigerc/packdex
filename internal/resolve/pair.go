package resolve

import (
	"slices"
	"strings"
	"time"

	"github.com/rigerc/packdex/internal/catalog"
	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/model"
)

const sameReleaseWindow = 7 * 24 * time.Hour

// PairBySize matches file to the counterpart project's files for the same
// Minecraft version and loader (SPEC section 5.3). It never guesses: the result
// is size with a candidate, or pending or none without one.
func PairBySize(file model.FileRef, version string, published time.Time, cs catalog.Candidates, minecraft, loaderName string) (model.Pairing, *catalog.Candidate) {
	// An incomplete list may hide a second file of the same size.
	if !cs.Complete || file.Size <= 0 {
		return model.PairPending, nil
	}
	var same []catalog.Candidate
	for _, c := range cs.Items {
		if c.File.Size == file.Size {
			same = append(same, c)
		}
	}
	drop := append(slices.Clone(loader.FileTags(loaderName, minecraft)), strings.ToLower(minecraft), "mc"+strings.ToLower(minecraft))
	want := versionTokens(version, drop)
	switch len(same) {
	case 0:
		return model.PairNone, nil
	case 1:
		c := same[0]
		near := !published.IsZero() && !c.Published.IsZero() && published.Sub(c.Published).Abs() <= sameReleaseWindow
		if !near && clearlyDiffers(want, versionTokens(c.Version, drop)) {
			return model.PairPending, nil
		}
		return model.PairSize, &c
	}
	left := keep(same, func(c catalog.Candidate) bool { return c.File.Filename == file.Filename })
	if len(left) == 0 && len(want) > 0 {
		left = keep(same, func(c catalog.Candidate) bool { return slices.Equal(versionTokens(c.Version, drop), want) })
	}
	if len(left) == 1 {
		return model.PairSize, &left[0]
	}
	return model.PairPending, nil
}

func keep(cs []catalog.Candidate, ok func(catalog.Candidate) bool) []catalog.Candidate {
	var out []catalog.Candidate
	for _, c := range cs {
		if ok(c) {
			out = append(out, c)
		}
	}
	return out
}

// versionTokens normalises a version: the Minecraft version, loader names and
// separators are dropped. Dots stay, so 0.7.3 never equals 0.73.
func versionTokens(v string, drop []string) []string {
	v = strings.ToLower(v)
	v = strings.TrimSuffix(strings.TrimSuffix(v, ".jar"), ".zip")
	fields := strings.FieldsFunc(v, func(r rune) bool { return strings.ContainsRune("-_+ ()[]/", r) })
	var out []string
	for _, f := range fields {
		if slices.Contains(drop, f) {
			continue
		}
		if len(f) > 1 && f[0] == 'v' && f[1] >= '0' && f[1] <= '9' {
			f = f[1:]
		}
		out = append(out, f)
	}
	return out
}

// clearlyDiffers is false when one version's tokens contain the other's, since
// display names often add the project name around the number.
func clearlyDiffers(a, b []string) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	if len(a) > len(b) {
		a, b = b, a
	}
	return slices.ContainsFunc(a, func(t string) bool { return !slices.Contains(b, t) })
}
