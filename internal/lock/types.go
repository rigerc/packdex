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
	Type         model.Type
	Name         string
	Version      string
	Side         model.Side // detected
	Source       model.Source
	Request      *manifest.Request // nil: only a dependency
	Dependencies []string          // sorted keys
	ModDexID     int64
	ModIDs       []string
	License      string
	Pairing      model.Pairing
	Files        map[model.Source]model.FileRef
	// Requirements holds the version ranges the jar's required dependencies
	// declare, keyed by mod ID: only minecraft, neoforge and forge, which the
	// loader check reads. Absent when the jar declares nothing checkable.
	Requirements map[string][]string
}

// File returns the record that is installed.
func (e Entry) File() model.FileRef { return e.Files[e.Source] }

// Path is the entry's path in the game folder.
func (e Entry) Path() string { return e.Type.Folder() + "/" + e.File().Filename }

// EffectiveSide applies the manifest override, if any.
func (e Entry) EffectiveSide(m manifest.Entry) model.Side {
	if m.Side != "" {
		return m.Side
	}
	return e.Side
}
