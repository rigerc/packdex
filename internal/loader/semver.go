package loader

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// This file orders versions and reads ranges as Fabric Loader does, in its
// SemanticVersionImpl and VersionPredicateParser. Quilt Loader does the same.

// semver is a version as Fabric Loader reads it: any number of components, an
// optional prerelease, and build data that never counts. A text that is not one
// is a plain string, which is only ever equal to itself.
type semver struct {
	text       string
	components []int // nil for a plain string
	wildcard   bool  // the components end in x: 1.2.x
	hasPre     bool  // "1.2-" has an empty prerelease, which comes before any other
	pre        string
}

var (
	semverPre    = regexp.MustCompile(`^([-0-9A-Za-z]+(\.[-0-9A-Za-z]+)*)?$`)
	semverNumber = regexp.MustCompile(`^(0|[1-9][0-9]*)$`)
)

func parseSemver(text string, wildcards bool) semver {
	plain := semver{text: text, components: nil, wildcard: false, hasPre: false, pre: ""}
	core, _, _ := strings.Cut(text, "+")
	v := plain
	core, v.pre, v.hasPre = strings.Cut(core, "-")
	if !semverPre.MatchString(v.pre) {
		return plain
	}
	for part := range strings.SplitSeq(core, ".") {
		if wildcards && (part == "x" || part == "X" || part == "*") {
			if v.hasPre || len(v.components) == 0 {
				return plain
			}
			v.wildcard = true
			continue
		}
		n, err := strconv.ParseInt(part, 10, 32)
		if err != nil || n < 0 || v.wildcard {
			return plain
		}
		v.components = append(v.components, int(n))
	}
	return v
}

func (v semver) at(i int) int {
	if i < len(v.components) {
		return v.components[i]
	}
	return 0
}

func (v semver) compare(o semver) int {
	if v.components == nil || o.components == nil {
		return strings.Compare(v.text, o.text)
	}
	for i := range max(len(v.components), len(o.components)) {
		if order := cmp.Compare(v.at(i), o.at(i)); order != 0 {
			return order
		}
	}
	switch {
	case !v.hasPre && !o.hasPre:
		return 0
	case !v.hasPre:
		return 1
	case !o.hasPre:
		return -1
	}
	dot := func(r rune) bool { return r == '.' }
	return slices.CompareFunc(strings.FieldsFunc(v.pre, dot), strings.FieldsFunc(o.pre, dot), func(a, b string) int {
		x, y := semverNumber.MatchString(a), semverNumber.MatchString(b)
		switch {
		case x && y:
			return cmp.Or(cmp.Compare(len(a), len(b)), strings.Compare(a, b))
		case x:
			return -1
		case y:
			return 1
		default:
			return strings.Compare(a, b)
		}
	})
}

// compareSemver orders two versions of a mod.
func compareSemver(a, b string) int {
	return parseSemver(a, false).compare(parseSemver(b, false))
}

// AnyOf joins ranges of which one must hold, as jars list them. It is "" when
// any version will do.
func AnyOf(ranges []string) string {
	for _, r := range ranges {
		if r = strings.TrimSpace(r); r == "" || r == "*" {
			return ""
		}
	}
	return strings.Join(ranges, " || ")
}

// semverSatisfies reports whether version is inside a range: predicates such as
// ">=1.2 <2-" that must all hold, or several such ranges joined with "||".
// readable is false when the loader would not accept the range.
func semverSatisfies(version, rng string) (ok, readable bool) {
	v := parseSemver(version, false)
	for alternative := range strings.SplitSeq(rng, "||") {
		inside := true
		for term := range strings.SplitSeq(alternative, " ") {
			if term = strings.TrimSpace(term); term == "" || term == "*" {
				continue
			}
			holds, parsed := semverTerm(v, term)
			if !parsed {
				return false, false
			}
			inside = inside && holds
		}
		ok = ok || inside
	}
	return ok, true
}

func semverTerm(v semver, term string) (ok, readable bool) {
	operator := "="
	for _, o := range []string{">=", "<=", ">", "<", "=", "~", "^"} {
		if rest, found := strings.CutPrefix(term, o); found {
			operator, term = o, rest
			break
		}
	}
	bound := parseSemver(term, true)
	if bound.components == nil {
		// Without an order only equality can be told, also for >= and the like.
		return v.text == bound.text, operator != ">" && operator != "<"
	}
	fixed := 0 // how many leading components must be the same
	switch operator {
	case "~":
		fixed = 2
	case "^":
		fixed = 1
	}
	if bound.wildcard {
		if operator != "=" {
			return false, false
		}
		fixed, bound.hasPre = len(bound.components), true
	}
	if v.components == nil {
		return false, true
	}
	order := v.compare(bound)
	switch {
	case fixed > 0:
		ok = order >= 0
		for i := range fixed {
			ok = ok && v.at(i) == bound.at(i)
		}
	case operator == ">=":
		ok = order >= 0
	case operator == "<=":
		ok = order <= 0
	case operator == ">":
		ok = order > 0
	case operator == "<":
		ok = order < 0
	default:
		ok = order == 0
	}
	return ok, true
}
