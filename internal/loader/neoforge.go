package loader

import (
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/rigerc/packdex/internal/model"
)

// crossover is the Minecraft version where NeoForge re-publishes Forge's
// artifacts as the forge artifact, and where mods are often tagged forge only.
const crossover = "1.20.1"

// NeoForge versions such as 21.1.269, 20.4.80-beta or 26.1.0.0-alpha.2+snapshot-3.
var neoforgeVersion = regexp.MustCompile(`^[0-9]{1,9}(\.[0-9]{1,9}){1,3}(-[0-9A-Za-z]+([.+-][0-9A-Za-z]+)*)?$`)

// neoforgeReady is the dedicated server's own message with NeoForge's log
// prefix. Anything looser would also match chat, or a mod that prints "Done".
var neoforgeReady = regexp.MustCompile(`^\[(?:\d{2}[A-Za-z]{3}\d{4} )?\d{2}:\d{2}:\d{2}(?:[.,]\d{1,3})?\] ` +
	`\[Server thread/INFO\] \[minecraft/DedicatedServer\]: ` +
	`Done \(\d+(?:[.,]\d+)?s\)! For help, type "help"$`)

type neoforgeLoader struct{}

func (neoforgeLoader) Name() string    { return model.LoaderNeoForge }
func (neoforgeLoader) Display() string { return "NeoForge" }

// ExportID is the same as the name; Fabric's and Quilt's are not.
func (neoforgeLoader) ExportID() string { return model.LoaderNeoForge }

func (neoforgeLoader) VersionExample() string { return "21.1.269" }

func (l neoforgeLoader) ValidVersion(version string) bool {
	return len(version) <= 64 && neoforgeVersion.MatchString(version)
}

// CheckLine rejects a NeoForge version that is not of the Minecraft version's
// line. NeoForge 1.20.1 descends from Forge and is numbered 47.1.x; from
// 1.20.2 on the loader numbers itself after the Minecraft version.
//
// A "-beta" or "+..." suffix is allowed; the components before it must all be
// numbers.
func (neoforgeLoader) CheckLine(minecraft, version string) error {
	line, err := neoforgeLine(minecraft)
	if err != nil {
		return err
	}
	bad := &model.Error{
		Code:    model.CodeManifestInvalid,
		Message: fmt.Sprintf("NeoForge %q is not a version for Minecraft %q, which needs the %s line", version, minecraft, line),
		Hint:    "Use a NeoForge version of the " + line + " line, such as " + line + ".1",
		Entries: nil, Err: nil,
	}
	base := version
	if cut := strings.IndexAny(base, "-+"); cut >= 0 {
		base = base[:cut]
	}
	components := strings.Split(base, ".")
	if len(components) != strings.Count(line, ".")+2 {
		return bad
	}
	for _, component := range components {
		if _, err := strconv.ParseUint(component, 10, 32); err != nil {
			return bad
		}
	}
	if !strings.HasPrefix(base, line+".") {
		return bad
	}
	return nil
}

// neoforgeLine returns the leading components that a NeoForge version for the
// Minecraft version starts with: "47.1" for 1.20.1, whose NeoForge descends
// from Forge, the last two parts of a 1.x version ("21.1" for 1.21.1), and all
// three parts from 26.1 on ("26.1.0" for 26.1, "26.1.2" for 26.1.2).
func neoforgeLine(minecraft string) (string, error) {
	if err := model.CheckMinecraft(minecraft); err != nil {
		return "", err
	}
	var n [3]int
	for i, part := range strings.Split(minecraft, ".") {
		v, err := strconv.ParseUint(part, 10, 16)
		if err != nil {
			return "", fmt.Errorf("reading Minecraft version %q: %w", minecraft, err)
		}
		n[i] = int(v)
	}
	switch {
	case n == [3]int{1, 20, 1}:
		return "47.1", nil
	case n[0] == 1:
		return fmt.Sprintf("%d.%d", n[1], n[2]), nil
	default:
		return fmt.Sprintf("%d.%d.%d", n[0], n[1], n[2]), nil
	}
}

func (neoforgeLoader) Fallback(minecraft string) (string, bool) {
	line, err := neoforgeLine(minecraft)
	if err != nil {
		return "", false
	}
	version, ok := neoforgeFallback[line]
	return version, ok
}

// VersionedMods has forge too: 1.20.1 mods made for Forge name it, and NeoForge
// answers with its own version.
func (neoforgeLoader) VersionedMods() map[string]string {
	return map[string]string{model.LoaderNeoForge: "NeoForge", "forge": "Forge"}
}

func (neoforgeLoader) ProvidedMods() []string {
	return []string{"java", "javafml", "lowcodefml", "fml"}
}

// Alias mirrors VersionSupportMatrix in NeoForge's FancyModLoader: 1.21.1 runs
// mods made for 1.21, and 1.21.8 those made for 1.21.7.
func (neoforgeLoader) Alias(minecraft, id string) string {
	switch minecraft + " " + id {
	case "1.21.1 minecraft":
		return "1.21"
	case "1.21.1 " + model.LoaderNeoForge:
		return "21.0.166"
	case "1.21.8 minecraft":
		return "1.21.7"
	case "1.21.8 " + model.LoaderNeoForge:
		return "21.7.26-beta"
	default:
		return ""
	}
}

func (neoforgeLoader) Satisfies(version, rng string) (ok, readable bool) {
	return Satisfies(version, rng)
}

func (neoforgeLoader) ModSatisfies(version, rng string) (ok, readable bool) {
	return ModSatisfies(version, rng)
}

func (neoforgeLoader) CompareMods(a, b string) int { return CompareModVersions(a, b) }

func (neoforgeLoader) PicksNewest() bool { return true }

func (neoforgeLoader) InstallArgs(_, _, dir string) []string {
	return []string{"--install-server", dir}
}

func (neoforgeLoader) LaunchArgs(file string) []string { return []string{"@" + file} }

func (neoforgeLoader) ReadyLine() *regexp.Regexp { return neoforgeReady }

// listingFor names the artifact whose published version list a Minecraft
// version's loader builds come from, and the prefix its versions carry there.
// The JSON list behind Client.Latest uses it.
func listingFor(minecraft string) (artifact, prefix string) {
	if minecraft == crossover {
		return "forge", minecraft + "-"
	}
	return model.LoaderNeoForge, ""
}

func (neoforgeLoader) FileLoaders(minecraft string) []string {
	if minecraft == crossover {
		return []string{model.LoaderNeoForge, "forge"}
	}
	return []string{model.LoaderNeoForge}
}

const (
	neoforgeRepo  = "https://maven.neoforged.net/releases"
	neoforgeGroup = "net/neoforged"
)

// neoforgeArtifact names the artifact and its version of a NeoForge build.
func neoforgeArtifact(minecraft, version string) (artifact, artifactVersion string) {
	if minecraft == crossover {
		return "forge", minecraft + "-" + version
	}
	return model.LoaderNeoForge, version
}

// ClientInstall describes the client side of NeoForge. The installer names the
// profile after its own artifact; 1.20.1's is Forge's.
func (l neoforgeLoader) ClientInstall(minecraft, version string) (ClientSpec, bool) {
	if !l.ValidVersion(version) {
		return ClientSpec{}, false
	}
	artifact, artifactVersion := neoforgeArtifact(minecraft, version)
	profile := artifact + "-" + version
	if minecraft == crossover {
		profile = minecraft + "-" + profile
	}
	return ClientSpec{
		Repo:          neoforgeRepo,
		Group:         neoforgeGroup,
		Artifact:      artifact,
		Version:       artifactVersion,
		InstallerName: artifact + "-" + artifactVersion + "-installer.jar",
		ProfileID:     profile,
	}, true
}

// ClientArgs are the installer's arguments to install the client into dir. The
// installer of 1.20.1 spells the option as Forge's did.
func (neoforgeLoader) ClientArgs(minecraft, _, dir string) []string {
	option := "--install-client"
	if minecraft == crossover {
		option = "--installClient"
	}
	return []string{option, dir}
}

// ServerInstall describes a NeoForge server installation. Minecraft 1.20.1
// predates the neoforge artifact: its installer is the forge artifact with the
// version prefixed by the Minecraft version.
func (l neoforgeLoader) ServerInstall(minecraft, version, goos string) (ServerSpec, bool) {
	if !l.ValidVersion(version) {
		return ServerSpec{}, false
	}
	artifact, artifactVersion := neoforgeArtifact(minecraft, version)
	args := "unix_args.txt"
	if goos == "windows" {
		args = "win_args.txt"
	}
	dir := path.Join("libraries", "net", "neoforged", artifact, artifactVersion)
	return ServerSpec{
		Repo:          neoforgeRepo,
		Group:         neoforgeGroup,
		Artifact:      artifact,
		Version:       artifactVersion,
		InstallerName: artifact + "-" + artifactVersion + "-installer.jar",
		VersionDir:    dir,
		LaunchFile:    path.Join(dir, args),
		Marker:        path.Join(dir, ".packdex-installed"),
		Installed:     artifactVersion,
		Extra:         "",
	}, true
}
