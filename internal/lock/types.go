// Package lock reads, writes and validates packdex.lock (SPEC section 3).
package lock

import (
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
)

// Filename is the lock's name in the pack folder.
const Filename = "packdex.lock"

// Lock is the content of packdex.lock.
type Lock struct {
	Minecraft string
	Loader    model.Loader
	Entries   map[string]Entry
}

// Entry is one resolved project.
type Entry struct {
	Type    model.Type
	Name    string
	Version string
	// Minecraft is the version the file is for when that is not the pack's, but
	// one of accept_minecraft.
	Minecraft    string
	Side         model.Side // detected
	Source       model.Source
	Request      *manifest.Request // nil: only a dependency
	Dependencies []string          // sorted keys
	ModDexID     int64
	License      string
	Pairing      model.Pairing
	Files        map[model.Source]model.FileRef
	// Mods holds the jar's own mod IDs with their versions, "" when unknown.
	Mods map[string]string
	// NestedMods is the same for the jars inside it. nil means that the jar was
	// not read in full, unlike an empty map.
	NestedMods map[string]string
	// Requirements holds what the jar's loader metadata requires, by mod ID.
	Requirements map[string][]model.Requirement
}

// File returns the record that is installed.
func (e Entry) File() model.FileRef { return e.Files[e.Source] }

// Path is the entry's path in the game folder.
func (e Entry) Path() string { return e.Type.Folder() + "/" + e.File().Filename }

// EffectiveSide is the side the entry with this key is installed on: the one set
// in the manifest, else the detected one, where server_mods_on_client turns
// server into both. m may be nil.
func (e Entry) EffectiveSide(m *manifest.Manifest, key string) model.Side {
	if m == nil {
		return e.Side
	}
	if rule, _, _ := m.Find(key); rule.Side != "" {
		return rule.Side
	}
	if e.Side == model.SideServer && m.ServerModsOnClient {
		return model.SideBoth
	}
	return e.Side
}
