package site

import (
	"slices"
	"strconv"
	"strings"

	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
)

// notSet is what a comparison shows for a setting that only the other pack has.
const notSet = "Not set"

// Setting is something that packdex.toml says about the pack as a whole.
type Setting struct {
	Label string
	Value string
	Code  bool // the value is a list of JVM flags
}

// Flags are the parts of a value that must each stay on one line.
func (s Setting) Flags() []string {
	if !s.Code {
		return nil
	}
	return strings.Fields(s.Value)
}

// settingLabels are in the order of the page.
func settingLabels() []string {
	return []string{
		"Authors", "License", "Player memory", "Player JVM flags", "Server memory", "Server JVM flags",
		"Also uses files for", "Server mods",
	}
}

// packSettings lists the settings that a pack has. Settings of this computer, in
// local.toml, are not for a public page, and neither are those that only matter
// to the pack's author.
func packSettings(m *manifest.Manifest) []Setting {
	accepted := ""
	if len(m.AcceptMinecraft) > 0 {
		accepted = "Minecraft " + inARow(m.AcceptMinecraft)
	}
	serverMods := ""
	if m.ServerModsOnClient {
		serverMods = "Also installed for players, for singleplayer"
	}
	values := []string{
		inARow(m.Authors), m.License, memoryText(m.Java.Client), flagsText(m.Java.Client),
		memoryText(m.Java.Server), flagsText(m.Java.Server), accepted, serverMods,
	}
	var out []Setting
	for i, label := range settingLabels() {
		if value := strings.TrimSpace(values[i]); value != "" {
			out = append(out, Setting{Label: label, Value: value, Code: strings.HasPrefix(value, "-XX:")})
		}
	}
	return out
}

func memoryText(s model.JavaSettings) string {
	switch {
	case s.Memory != 0 && s.MinMemory != 0:
		return memorySize(s.Memory) + ", starting with " + memorySize(s.MinMemory)
	case s.Memory != 0:
		return memorySize(s.Memory)
	case s.MinMemory != 0:
		return "Starting with " + memorySize(s.MinMemory)
	default:
		return ""
	}
}

// flagsText tells a pack that wants no flags from one that says nothing.
func flagsText(s model.JavaSettings) string {
	if s.Flags != nil && len(s.Flags) == 0 {
		return "None"
	}
	return strings.Join(s.Flags, " ")
}

func memorySize(mb int) string {
	if mb%1024 == 0 {
		return strconv.Itoa(mb/1024) + " GB"
	}
	return strconv.Itoa(mb) + " MB"
}

// sharedSettings are the labels of the settings that at least one page has.
func sharedSettings(pages []Page) []string {
	return slices.DeleteFunc(settingLabels(), func(label string) bool {
		return !slices.ContainsFunc(pages, func(p Page) bool { return settingValue(p, label) != notSet })
	})
}

func settingValue(p Page, label string) string {
	for _, s := range p.Settings {
		if s.Label == label {
			return s.Value
		}
	}
	return notSet
}
