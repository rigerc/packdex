// Package model holds the vocabulary shared by every packdex package. It
// imports nothing else from the project.
package model

// Source names where a file comes from.
type Source string

// Known sources.
const (
	Modrinth   Source = "modrinth"
	CurseForge Source = "curseforge"
	GitHub     Source = "github"
	URL        Source = "url"
	Local      Source = "local"
)

// Counterpart returns the other platform for modrinth and curseforge, else "".
func (s Source) Counterpart() Source {
	switch s {
	case Modrinth:
		return CurseForge
	case CurseForge:
		return Modrinth
	default:
		return ""
	}
}

// Side says where an entry is installed.
type Side string

// Known sides.
const (
	SideBoth   Side = "both"
	SideClient Side = "client"
	SideServer Side = "server"
)

// On reports whether an entry with side s is installed on target.
func (s Side) On(target Side) bool { return s == SideBoth || s == target }

// Type is the kind of an entry.
type Type string

// Known entry types.
const (
	TypeMod          Type = "mod"
	TypeResourcePack Type = "resourcepack"
	TypeShader       Type = "shader"
)

// Types lists all entry types in manifest table order.
func Types() []Type { return []Type{TypeMod, TypeResourcePack, TypeShader} }

// Folder is the game folder entries of this type are installed to.
func (t Type) Folder() string {
	switch t {
	case TypeResourcePack:
		return "resourcepacks"
	case TypeShader:
		return "shaderpacks"
	default:
		return "mods"
	}
}

// Table is the packdex.toml table holding entries of this type.
func (t Type) Table() string {
	switch t {
	case TypeResourcePack:
		return "resourcepacks"
	case TypeShader:
		return "shaders"
	default:
		return "mods"
	}
}

// Channel is a release type, ordered release > beta > alpha in stability.
type Channel string

// Known channels.
const (
	ChannelRelease Channel = "release"
	ChannelBeta    Channel = "beta"
	ChannelAlpha   Channel = "alpha"
)

// Allows reports whether a file of type other is acceptable when c is the
// least stable type allowed. An empty c means release.
func (c Channel) Allows(other Channel) bool { return other.rank() <= c.rank() }

func (c Channel) rank() int {
	switch c {
	case ChannelBeta:
		return 1
	case ChannelAlpha:
		return 2
	default:
		return 0
	}
}

// Pairing says how the two platform files of an entry were matched.
type Pairing string

// Pairing values, SPEC section 3.4.
const (
	PairSHA1        Pairing = "sha1"
	PairFingerprint Pairing = "fingerprint"
	PairManual      Pairing = "manual"
	PairSize        Pairing = "size"
	PairPending     Pairing = "pending"
	PairNone        Pairing = "none"
)

// Paired reports whether the value requires both platform records.
func (p Pairing) Paired() bool { return p != PairPending && p != PairNone && p != "" }

// Exact reports whether the two files are proven identical.
func (p Pairing) Exact() bool { return p == PairSHA1 || p == PairFingerprint }

// Strength orders pairings; a lookup may only replace a weaker value with a
// stronger one while the file is unchanged.
func (p Pairing) Strength() int {
	switch p {
	case PairSHA1, PairFingerprint:
		return 4
	case PairManual:
		return 3
	case PairSize:
		return 2
	case PairNone:
		return 1
	default:
		return 0
	}
}

// Loader is a mod loader and its exact version.
type Loader struct {
	Name    string `json:"name" toml:"name"`
	Version string `json:"version" toml:"version"`
}

// The loaders of format 1.
const (
	LoaderNeoForge = "neoforge"
	LoaderFabric   = "fabric"
	LoaderQuilt    = "quilt"
)

// LauncherName names a supported Minecraft launcher (SPEC section 4.4).
type LauncherName string

// Known launchers.
const (
	LauncherPrism       LauncherName = "prism"
	LauncherPandora     LauncherName = "pandora"
	LauncherCmdLauncher LauncherName = "cmd-launcher"
)

// LauncherPackdex is packdex's own launcher. It is not in LauncherNames: it has
// no settings of its own and cannot be linked.
const LauncherPackdex LauncherName = "packdex"

// LauncherNames lists the known launchers in plan order.
func LauncherNames() []LauncherName {
	return []LauncherName{LauncherPrism, LauncherPandora, LauncherCmdLauncher}
}

// Hashes are lowercase hex digests plus the CurseForge fingerprint. SHA512 is
// the only integrity hash; the others are for matching.
type Hashes struct {
	SHA1        string
	SHA512      string
	Fingerprint uint32 // 0 means unknown
}

// FileRef identifies one downloadable file on one source. Only the fields that
// apply to Source are set. ProjectID and FileID are strings on every platform;
// CurseForge uses the decimal form.
type FileRef struct {
	Source    Source
	ProjectID string
	FileID    string // Modrinth version ID or CurseForge file ID
	Repo      string // github
	Tag       string // github
	Path      string // local, relative to the pack folder
	Filename  string
	Size      int64
	Hashes    Hashes
	URL       string
	// Distribution is CurseForge's third-party distribution flag; nil is unknown.
	Distribution *bool
}
