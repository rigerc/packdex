// Package manifest reads, validates and edits packdex.toml (SPEC section 2).
package manifest

import "github.com/rigerc/packdex/internal/model"

// Filename is the manifest's name in the pack folder.
const Filename = "packdex.toml"

// Manifest is a validated packdex.toml with defaults applied to Targets and
// Prefer. Entry defaults are left to the accessor methods.
type Manifest struct {
	Format    int
	Name      string
	Version   string
	Summary   string
	Authors   []string
	License   string
	Minecraft string
	// AcceptMinecraft lists other Minecraft versions whose files will do when
	// there is none for Minecraft, most preferred first.
	AcceptMinecraft []string
	Loader          model.Loader
	// ServerModsOnClient installs entries detected as server on the client too,
	// since a singleplayer world runs the server inside the client.
	ServerModsOnClient bool
	Targets            []model.Source
	Prefer             []model.Source
	// Java holds the recommended memory and JVM flags. It is policy: changing it
	// does not make the lock stale.
	Java          model.Java
	Mods          map[string]Entry
	ResourcePacks map[string]Entry
	Shaders       map[string]Entry
}

// Request holds the resolution fields of an entry. Changing one makes the lock
// stale, and the lock stores a copy. The zero value is "{}".
type Request struct {
	Source             model.Source
	Modrinth           string
	CurseForge         string // decimal ID or slug; integers are normalised to decimal
	Repo               string
	Tag                string
	Asset              string
	URL                string
	SHA512             string
	Path               string
	Pin                string
	Channel            model.Channel // "" when unset
	IgnoreDependencies []string
}

// Entry is one project in the manifest.
type Entry struct {
	Request
	Side         model.Side // "" means use the detected side
	Optional     bool
	Default      *bool // nil means true
	Redistribute *bool // nil means decided by the license
}

// StartsOn reports whether the entry is installed by default.
func (e Entry) StartsOn() bool { return !e.Optional || e.Default == nil || *e.Default }

// Table returns the entries of one type. The map may be nil.
func (m *Manifest) Table(t model.Type) map[string]Entry {
	switch t {
	case model.TypeResourcePack:
		return m.ResourcePacks
	case model.TypeShader:
		return m.Shaders
	default:
		return m.Mods
	}
}

// Find returns the entry with the given key and its type.
func (m *Manifest) Find(key string) (Entry, model.Type, bool) {
	for _, t := range model.Types() {
		if e, ok := m.Table(t)[key]; ok {
			return e, t, true
		}
	}
	return Entry{}, "", false
}
