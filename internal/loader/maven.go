package loader

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
)

// CompareModVersions orders two mod versions as Maven's ComparableVersion does,
// which is how the loader orders them. Every text is a version, so there is no
// failure: 1.0-beta < 1.0 = 1.0.0 < 1.0a-1 < 1.0.1.
func CompareModVersions(a, b string) int {
	return parseMaven(a).compare(parseMaven(b))
}

// mavenItem is a number, a qualifier or a list of items. The zero value stands
// for a missing item.
type mavenItem struct {
	kind   mavenKind
	number string // without leading zeros; "" is zero
	text   string // a qualifier, spelled out
	list   []*mavenItem
}

type mavenKind int

const (
	mavenNone mavenKind = iota
	mavenNumber
	mavenText
	mavenList
)

// qualifiers are ordered; "" is the release itself. Unknown ones come after.
var qualifiers = []string{"alpha", "beta", "milestone", "rc", "snapshot", "", "sp"}

func numberItem(digits string) *mavenItem {
	return &mavenItem{kind: mavenNumber, number: strings.TrimLeft(digits, "0"), text: "", list: nil}
}

func textItem(text string, beforeDigit bool) *mavenItem {
	if beforeDigit {
		switch text {
		case "a":
			text = "alpha"
		case "b":
			text = "beta"
		case "m":
			text = "milestone"
		}
	}
	switch text {
	case "ga", "final", "release":
		text = ""
	case "cr":
		text = "rc"
	}
	return &mavenItem{kind: mavenText, number: "", text: text, list: nil}
}

func listItem() *mavenItem { return &mavenItem{kind: mavenList, number: "", text: "", list: nil} }

func parseMaven(version string) *mavenItem {
	version = strings.ToLower(strings.TrimSpace(version))
	root := listItem()
	stack := []*mavenItem{root}
	current := root
	add := func(item *mavenItem) { current.list = append(current.list, item) }
	nest := func() {
		inner := listItem()
		add(inner)
		current = inner
		stack = append(stack, inner)
	}
	start, digits := 0, false
	token := func(end int, beforeDigit bool) *mavenItem {
		switch {
		case end == start:
			return numberItem("0")
		case digits:
			return numberItem(version[start:end])
		default:
			return textItem(version[start:end], beforeDigit)
		}
	}
	for i := range len(version) {
		c := version[i]
		isDigit := c >= '0' && c <= '9'
		switch {
		case c == '.' || c == '-':
			add(token(i, false))
			start = i + 1
			if c == '-' {
				nest()
			}
		case isDigit != digits && i > start:
			// 1b2 reads as 1-b-2.
			add(token(i, isDigit))
			start = i
			nest()
			digits = isDigit
		default:
			digits = isDigit
		}
	}
	if len(version) > start {
		add(token(len(version), false))
	}
	for _, list := range slices.Backward(stack) {
		list.normalize()
	}
	return root
}

// normalize drops trailing items that say nothing, so that 1.0.0 equals 1.
func (m *mavenItem) normalize() {
	for i, item := range slices.Backward(m.list) {
		if item.empty() {
			m.list = slices.Delete(m.list, i, i+1)
		} else if item.kind != mavenList {
			return
		}
	}
}

func (m *mavenItem) empty() bool { return m.number == "" && m.text == "" && len(m.list) == 0 }

func (m *mavenItem) compare(o *mavenItem) int {
	if o.kind == mavenNone {
		return m.compareToNone()
	}
	if m.kind == mavenNone {
		return -o.compareToNone()
	}
	if m.kind != o.kind {
		// A qualifier comes before a list, and a list before a number.
		rank := map[mavenKind]int{mavenText: 0, mavenList: 1, mavenNumber: 2}
		return cmp.Compare(rank[m.kind], rank[o.kind])
	}
	switch m.kind {
	case mavenNumber:
		return cmp.Or(cmp.Compare(len(m.number), len(o.number)), strings.Compare(m.number, o.number))
	case mavenText:
		return strings.Compare(rankQualifier(m.text), rankQualifier(o.text))
	default:
		none := &mavenItem{kind: mavenNone, number: "", text: "", list: nil}
		at := func(list []*mavenItem, i int) *mavenItem {
			if i < len(list) {
				return list[i]
			}
			return none
		}
		for i := range max(len(m.list), len(o.list)) {
			if order := at(m.list, i).compare(at(o.list, i)); order != 0 {
				return order
			}
		}
		return 0
	}
}

func (m *mavenItem) compareToNone() int {
	switch m.kind {
	case mavenNumber:
		return cmp.Compare(len(m.number), 0)
	case mavenText:
		return strings.Compare(rankQualifier(m.text), rankQualifier(""))
	default:
		for _, item := range m.list {
			if order := item.compareToNone(); order != 0 {
				return order
			}
		}
		return 0
	}
}

// rankQualifier gives a text whose order is that of the qualifiers.
func rankQualifier(text string) string {
	if i := slices.Index(qualifiers, text); i >= 0 {
		return strconv.Itoa(i)
	}
	return strconv.Itoa(len(qualifiers)) + "-" + text
}
