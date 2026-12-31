// Package loader describes mod loaders: how packdex names them, which platform
// file tags count as a loader's files for a Minecraft version, which loader
// versions belong to a Minecraft version's line, and what installing the
// loader's server side needs. Its values only carry facts: the registry and
// the range parser read nothing but their arguments. The one exception is
// Client (client.go), which reads the version lists that the loaders publish. Loaders know nothing about launchers; a launcher adapter that needs a
// loader-specific identifier, such as Prism's component uid, maps loader names
// itself.
package loader

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/rigerc/packdex/internal/model"
)

// Loader describes one mod loader. Loaders are stateless: one value each, in
// the registry.
type Loader interface {
	// Name is the loader's identifier in packdex.toml, packdex.lock, platform
	// filters and export formats, such as "neoforge".
	Name() string
	// Display is the loader's human-readable name for prompts and messages,
	// such as "NeoForge".
	Display() string
	// VersionExample is a version as the loader publishes it, for error hints.
	VersionExample() string
	// ValidVersion reports whether version is a version as the loader publishes
	// it, at most 64 characters long.
	ValidVersion(version string) bool
	// FileLoaders lists the loader tags that a platform file may carry to count
	// as this loader's file for that Minecraft version, most preferred first.
	// An empty minecraft matches every version.
	FileLoaders(minecraft string) []string
	// ExportID is the loader's key in the dependencies of a Modrinth pack.
	ExportID() string
	// Fallback returns the newest release for the Minecraft version known at
	// build time, and whether there is one.
	Fallback(minecraft string) (string, bool)
	ModRules
}

// ModRules is how a loader reads what mods require (SPEC sections 5.1 and 5.4).
type ModRules interface {
	// VersionedMods holds the mod IDs that stand for the loader itself, with the
	// name to show for each. Ranges for them are about the loader's version.
	VersionedMods() map[string]string
	// ProvidedMods lists the other mod IDs that every game with this loader has
	// without a jar in the pack.
	ProvidedMods() []string
	// Alias names an older version of the game or the loader, by mod ID, whose
	// mods the loader also accepts on this Minecraft version, or "".
	Alias(minecraft, id string) string
	// Satisfies reports whether a version of the game or the loader is inside a
	// range. readable is false for a range that says nothing checkable.
	Satisfies(version, rng string) (ok, readable bool)
	// ModSatisfies is Satisfies for the versions of mods.
	ModSatisfies(version, rng string) (ok, readable bool)
	// CompareMods orders two versions of a mod as the loader does.
	CompareMods(a, b string) int
	// PicksNewest says which copy of a mod starts when jars bring several: always
	// the newest, or else any that suits the other mods.
	PicksNewest() bool
}

// ServerInstaller is the knowledge needed to install the loader's server side
// (SPEC section 4.5). Loaders without a server installer, such as vanilla, do
// not implement it.
type ServerInstaller interface {
	// ServerInstall describes the installer to fetch and run for this Minecraft
	// and loader version, for a Go GOOS value. It is false when the loader has
	// no server installer for them.
	ServerInstall(minecraft, version, goos string) (ServerSpec, bool)
	// InstallArgs are the installer's own arguments to install into dir.
	InstallArgs(minecraft, version, dir string) []string
	// LaunchArgs are the arguments for Java that start the server from the file
	// that the installer left.
	LaunchArgs(file string) []string
	// ReadyLine matches the console line that says the server is ready.
	ReadyLine() *regexp.Regexp
}

// ClientInstaller is the knowledge needed to install the loader's client side
// for packdex's own launcher (SPEC section 4.4). Loaders without a client
// installer that packdex can run do not implement it.
type ClientInstaller interface {
	// ClientInstall describes the installer to fetch and run for this Minecraft
	// and loader version. It is false when there is none for them.
	ClientInstall(minecraft, version string) (ClientSpec, bool)
	// ClientArgs are the installer's own arguments to install into dir.
	ClientArgs(minecraft, version, dir string) []string
}

// LineChecker is the knowledge of which loader versions belong to a Minecraft
// version: loaders that number their versions after the game line implement
// it, and the manifest, lock and server-install checks run it after the shape
// check.
type LineChecker interface {
	// CheckLine rejects a loader version that is not of the Minecraft
	// version's line.
	CheckLine(minecraft, version string) error
}

// CheckLine validates a loader version against the Minecraft version for the
// named loader. Loaders without line knowledge, whose versions run on every
// Minecraft version, accept every well-shaped one; an unknown loader name is an error.
func CheckLine(name, minecraft, version string) error {
	l, err := Get(name)
	if err != nil {
		return err
	}
	if line, ok := l.(LineChecker); ok {
		return line.CheckLine(minecraft, version)
	}
	if !l.ValidVersion(version) {
		return &model.Error{
			Code: model.CodeManifestInvalid, Message: fmt.Sprintf("%q is not a %s version", version, l.Display()),
			Hint: "Use a version as " + l.Display() + " publishes it, such as " + l.VersionExample(), Entries: nil, Err: nil,
		}
	}
	return nil
}

// ServerSpec describes one server-side loader installation: which installer to
// fetch from where, and where its files land.
type ServerSpec struct {
	Repo     string // installer repository base URL, without a trailing slash
	Group    string // artifact group path with slashes, below Repo
	Artifact string // artifact name, such as neoforge
	Version  string // artifact version as published, such as 1.20.1-47.1.106

	// InstallerName is the installer's file name, derived from Artifact and
	// Version.
	InstallerName string
	// VersionDir is the libraries path of the installation, with forward
	// slashes.
	VersionDir string
	// LaunchFile is what the installer leaves to start the server from, with
	// forward slashes: the JVM arguments file, which depends on the GOOS of the
	// system that will run the server, or a jar.
	LaunchFile string
	// Marker is the file in which packdex notes a finished installation, and
	// Installed what it holds then.
	Marker, Installed string
	// Extra is another file that the installer leaves in the server folder
	// itself, or "".
	Extra string
}

// ClientSpec describes one client-side loader installation: which installer to
// fetch from where, and the profile that it writes. The fields that it shares
// with ServerSpec mean the same.
type ClientSpec struct {
	Repo, Group, Artifact, Version string
	InstallerName                  string
	// ProfileID names the folder and the JSON below versions/ that the installer
	// writes.
	ProfileID string
}

// Default is the name of the loader of a new pack.
const Default = model.LoaderNeoForge

// All lists the supported loaders in a stable order.
func All() []Loader {
	return []Loader{neoforgeLoader{}, fabricLoader{}, quiltLoader{}}
}

// ByName returns the loader with that exact name.
func ByName(name string) (Loader, bool) {
	for _, l := range All() {
		if l.Name() == name {
			return l, true
		}
	}
	return nil, false
}

// Get is ByName with an error that names the supported loaders.
func Get(name string) (Loader, error) {
	l, ok := ByName(name)
	if !ok {
		return nil, &model.Error{
			Code: model.CodeManifestInvalid, Message: fmt.Sprintf("unsupported loader %q", name),
			Hint: "Use " + Names(), Entries: nil, Err: nil,
		}
	}
	return l, nil
}

// Server returns the server knowledge of the loader with that name.
func Server(name string) (ServerInstaller, error) {
	l, err := Get(name)
	if err != nil {
		return nil, err
	}
	s, ok := l.(ServerInstaller)
	if !ok {
		return nil, &model.Error{
			Code: model.CodeUsage, Message: l.Display() + " has no server installer",
			Hint: "Run the server yourself", Entries: nil, Err: nil,
		}
	}
	return s, nil
}

// ClientSide returns the client knowledge of the loader with that name.
func ClientSide(name string) (ClientInstaller, error) {
	l, err := Get(name)
	if err != nil {
		return nil, err
	}
	c, ok := l.(ClientInstaller)
	if !ok {
		return nil, &model.Error{
			Code: model.CodeUsage, Message: "packdex's own launcher cannot start " + l.Display() + " yet",
			Hint: "Link the pack to a launcher with `packdex launcher link`", Entries: nil, Err: nil,
		}
	}
	return c, nil
}

// FileTags is FileLoaders of the loader with that name; a name that is not a
// supported loader stands for itself.
func FileTags(name, minecraft string) []string {
	if l, ok := ByName(name); ok {
		return l.FileLoaders(minecraft)
	}
	if name == "" {
		return nil
	}
	return []string{name}
}

// Display returns the loader's name for messages; an unknown one stays as it is.
func Display(name string) string {
	if l, ok := ByName(name); ok {
		return l.Display()
	}
	return name
}

// Valid reports whether name is a supported loader name.
func Valid(name string) bool {
	_, ok := ByName(name)
	return ok
}

// Names returns a phrase of the supported loader names in quotes, for messages.
func Names() string {
	return phrase(func(l Loader) string { return strconv.Quote(l.Name()) })
}

// Supported returns a phrase naming the supported loaders for a person.
func Supported() string { return phrase(Loader.Display) }

func phrase(name func(Loader) string) string {
	var shown []string
	for _, l := range All() {
		shown = append(shown, name(l))
	}
	last := len(shown) - 1
	return strings.Join(shown[:last], ", ") + " or " + shown[last]
}
