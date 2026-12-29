// Package license decides whether a file may be bundled (SPEC section 6.3).
package license

import (
	_ "embed" // the OSI list
	"regexp"
	"slices"
	"strings"

	"github.com/rigerc/packdex/internal/model"
)

// Decision is the outcome of the bundling rules.
type Decision string

// Decisions.
const (
	Bundle     Decision = "bundle"
	BundleWarn Decision = "warn"
	Stop       Decision = "stop"
)

// Input is what the decision depends on.
type Input struct {
	Redistribute *bool
	Distribution *bool // CurseForge flag
	Source       model.Source
	License      string // SPDX ID or LicenseRef-*, "" when unknown
}

// Decide applies the first matching row and returns a human-readable reason.
func Decide(in Input) (decision Decision, reason string) {
	switch {
	case in.Redistribute != nil && !*in.Redistribute:
		return Stop, "redistribute = false is set for this entry"
	case in.Redistribute != nil:
		return Bundle, "redistribute = true is set for this entry"
	case in.Distribution != nil && !*in.Distribution:
		return Stop, "the author disabled third-party distribution on CurseForge"
	case in.Source == model.Local:
		return BundleWarn, "local file: check that you may redistribute it"
	}
	switch classify(in.License) {
	case forbidden:
		return Stop, "the license is All Rights Reserved"
	case allowed:
		return Bundle, "the license " + in.License + " allows redistribution"
	}
	if strings.TrimSpace(in.License) == "" {
		return BundleWarn, "no license is known"
	}
	return BundleWarn, "the license " + in.License + " is not recognised"
}

type class int

const (
	unknown class = iota
	allowed
	forbidden
)

//go:embed osi.txt
var osiList string

var (
	// Creative Commons without the NC and ND restrictions, including ports
	// such as CC-BY-SA-3.0-DE.
	creativeCommons = regexp.MustCompile(`^(cc0(-1\.0)?|cc-by(-sa)?(-[1-4]\.[0-9](-[a-z]{2,3})?)?)$`)
	orOperator      = regexp.MustCompile(`(?i)\s+or\s+`)
	andOperator     = regexp.MustCompile(`(?i)\s+and\s+`)
	separators      = strings.NewReplacer(" ", "", "-", "", "_", "")
)

// classify handles one identifier or a flat OR or AND expression. Anything more
// involved is not interpreted.
func classify(expression string) class {
	expression = strings.TrimSpace(expression)
	if isReserved(expression) {
		return forbidden
	}
	// Outer parentheses around a flat expression change nothing.
	if inner, ok := strings.CutPrefix(expression, "("); ok {
		if inner, ok = strings.CutSuffix(inner, ")"); ok && !strings.ContainsAny(inner, "()") {
			expression = strings.TrimSpace(inner)
		}
	}
	or := orOperator.Split(expression, -1)
	and := andOperator.Split(expression, -1)
	nested := strings.ContainsAny(expression, "()") || (len(or) > 1 && len(and) > 1)
	switch {
	case nested:
		// Do not guess the precedence, but never loosen a reservation.
		terms := strings.FieldsFunc(expression, func(r rune) bool { return r == '(' || r == ')' || r == ' ' })
		if slices.ContainsFunc(terms, isReserved) {
			return forbidden
		}
		return unknown
	case len(or) > 1:
		// The recipient chooses one, so one acceptable choice is enough.
		classes := classifyAll(or)
		if slices.Contains(classes, allowed) {
			return allowed
		}
		if slices.Contains(classes, unknown) {
			return unknown
		}
		return forbidden
	case len(and) > 1:
		classes := classifyAll(and)
		if slices.Contains(classes, forbidden) {
			return forbidden
		}
		if slices.Contains(classes, unknown) {
			return unknown
		}
		return allowed
	}
	return classifyID(expression)
}

func classifyAll(terms []string) []class {
	out := make([]class, len(terms))
	for i, term := range terms {
		out[i] = classifyID(term)
	}
	return out
}

func classifyID(id string) class {
	// An exception after WITH only grants more than the license itself.
	fields := strings.Fields(id)
	if len(fields) == 3 && strings.EqualFold(fields[1], "with") {
		id = fields[0]
	}
	id = strings.ToLower(strings.TrimSpace(id))
	if isReserved(id) {
		return forbidden
	}
	base := id
	for _, suffix := range []string{"+", "-only", "-or-later"} {
		base = strings.TrimSuffix(base, suffix)
	}
	for _, candidate := range []string{id, base} {
		if creativeCommons.MatchString(candidate) || isOSI(candidate) {
			return allowed
		}
	}
	return unknown
}

func isReserved(id string) bool {
	name := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(id)), "licenseref-")
	switch separators.Replace(name) {
	case "allrightsreserved", "arr":
		return true
	}
	return false
}

func isOSI(id string) bool {
	for line := range strings.Lines(osiList) {
		if !strings.HasPrefix(line, "#") && strings.EqualFold(strings.TrimSpace(line), id) {
			return true
		}
	}
	return false
}
