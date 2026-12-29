package loader

import "strings"

// Unsatisfied lists the ranges of a version list that version does not
// satisfy. Requirements are conjunctive: every range must hold, and an
// unparseable range holds nothing.
func Unsatisfied(version string, ranges []string) []string {
	var out []string
	for _, rng := range ranges {
		if !Satisfies(version, rng) {
			out = append(out, rng)
		}
	}
	return out
}

// Satisfies reports whether version is inside a Maven version range, the
// form mod jars use: "[21.1.0,)", "[21,)", "[1.0,2.0]" and a bare "21.1.65"
// for an exact match. Several ranges separated by commas are alternatives;
// any of them matching is enough. A range or version that cannot be parsed
// reports false: callers treat that as unreadable metadata, never as
// satisfied.
func Satisfies(version, rng string) bool {
	for _, set := range splitRanges(rng) {
		if satisfiesOne(version, strings.TrimSpace(set)) {
			return true
		}
	}
	return false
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

// satisfiesOne reports whether version matches one range: "[a,b]", "(a,b)",
// either end empty for unbounded, a bare version for an exact match, or the
// NeoForged default "*" for anything.
func satisfiesOne(version, rng string) bool {
	if rng == "" {
		return false
	}
	if rng[0] != '[' && rng[0] != '(' {
		return rng == "*" || sameVersionText(version, rng)
	}
	closing := rng[len(rng)-1]
	if len(rng) < 2 || closing != ']' && closing != ')' {
		return false
	}
	inner := rng[1 : len(rng)-1]
	low, high, found := strings.Cut(inner, ",")
	if !found {
		// "[1.0]" names one version inclusively.
		return sameVersionText(version, inner)
	}
	low, high = strings.TrimSpace(low), strings.TrimSpace(high)
	if low != "" {
		order, ok := compareVersionText(version, low)
		if !ok || order < 0 || order == 0 && rng[0] == '(' {
			return false
		}
	}
	if high != "" {
		order, ok := compareVersionText(version, high)
		if !ok || order > 0 || order == 0 && closing == ')' {
			return false
		}
	}
	return true
}

// sameVersionText reports whether two versions are equal by their numeric
// components.
func sameVersionText(a, b string) bool {
	order, ok := compareVersionText(a, b)
	return ok && order == 0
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
