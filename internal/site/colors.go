package site

import (
	"fmt"
	"html/template"
	"slices"
	"strings"
)

// categoryOther is whose colour a category gets that has none of its own.
const categoryOther = "other"

// lineColor is one line colour: the deep one for light ground, on which white
// text is readable, and the bright one for dark ground, for dark text.
type lineColor struct {
	name  string
	light string
	dark  string
}

// categoryColors are fixed, so that a category looks the same in every pack.
func categoryColors() []lineColor {
	return []lineColor{
		{"adventure", "#0f7a3d", "#38c172"},
		{"cursed", "#7a4b4b", "#d3a6a6"},
		{"decoration", "#c21f6a", "#ff5fa2"},
		{"economy", "#7a5c00", "#ffd54a"},
		{"equipment", "#a32440", "#e8505b"},
		{"food", "#b0307a", "#ff7ab8"},
		{"game-mechanics", "#6a42d6", "#a78bfa"},
		{"library", "#5d687d", "#b9c2d3"},
		{"magic", "#8e24b8", "#d58bff"},
		{"management", "#46556f", "#7f8ea8"},
		{"minigame", "#b03a12", "#ff8a65"},
		{"mobs", "#5a6e00", "#b5d334"},
		{"optimization", "#0b62c4", "#3d9bff"},
		{"social", "#00706a", "#6ee7d8"},
		{"storage", "#7d5a1c", "#d6a35c"},
		{"technology", "#c9200f", "#ff3b30"},
		{"transportation", "#a35400", "#ff9f1c"},
		{"utility", "#51658f", "#8fa3c8"},
		{"worldgen", "#0b7479", "#19c3c9"},
		{categoryOther, "#3a4255", "#e6ebfa"},
	}
}

// needColors are the colours of the mods that others need, in this order. Mods
// have no colour of their own.
func needColors() []string {
	return []string{
		"technology", "optimization", "transportation", "worldgen", "decoration", "adventure", "game-mechanics",
		"economy", "equipment", "mobs", "social", "magic", "storage", "library",
	}
}

// classOf is the CSS class with a category's colour. It only returns names from
// categoryColors, so it is safe in a style.
func classOf(category string) string {
	if !slices.ContainsFunc(categoryColors(), func(c lineColor) bool { return c.name == category }) {
		category = categoryOther
	}
	return "k-" + category
}

func colorCSS() string {
	var values, classes strings.Builder
	colors := packColors()
	for _, c := range categoryColors() {
		c.name = classOf(c.name)
		colors = append(colors, c)
	}
	for _, c := range colors {
		fmt.Fprintf(&values, "--%s:light-dark(%s,%s);", c.name, c.light, c.dark)
		fmt.Fprintf(&classes, ".%s{--c:var(--%s)}\n", c.name, c.name)
	}
	return ":root{" + values.String() + "}\n" + classes.String()
}

// ringStyle gives the ring of a stop an equal part for each line that the mod is
// on. A single line needs no style. The classes must come from classOf or
// packClass.
func ringStyle(classes []string) template.CSS {
	if len(classes) < 2 {
		return ""
	}
	parts := make([]string, len(classes))
	for i, class := range classes {
		share := 100 / float64(len(classes))
		parts[i] = fmt.Sprintf("var(--%s) %.4g%% %.4g%%", class, float64(i)*share, float64(i+1)*share)
	}
	return template.CSS("--ring:conic-gradient(" + strings.Join(parts, ",") + ")") // #nosec G203 -- fixed names and numbers
}

// meshBlobs is how many colours the background mixes.
const meshBlobs = 5

// meshStyles gives the background the colours of the page's first lines, so that
// every pack looks different. The classes must be as for ringStyle.
func meshStyles(classes []string) []template.CSS {
	if len(classes) == 0 {
		return nil
	}
	classes = classes[:min(len(classes), meshBlobs)]
	out := make([]template.CSS, meshBlobs)
	for i := range out {
		out[i] = template.CSS("--m:var(--" + classes[i%len(classes)] + ")") // #nosec G203 -- fixed names
	}
	return out
}
