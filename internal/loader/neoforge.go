package loader

import (
	"path"
	"regexp"

	"github.com/rigerc/packdex/internal/model"
)

// crossover is the Minecraft version where NeoForge re-publishes Forge's
// artifacts as the forge artifact, and where mods are often tagged forge only.
const crossover = "1.20.1"

// NeoForge versions such as 21.1.269, 20.4.80-beta or 26.1.0.0-alpha.2+snapshot-3.
var neoforgeVersion = regexp.MustCompile(`^[0-9]{1,9}(\.[0-9]{1,9}){1,3}(-[0-9A-Za-z]+([.+-][0-9A-Za-z]+)*)?$`)

type neoforgeLoader struct{}

func (neoforgeLoader) Name() string    { return model.LoaderNeoForge }
func (neoforgeLoader) Display() string { return "NeoForge" }

func (neoforgeLoader) VersionExample() string { return "21.1.269" }

func (l neoforgeLoader) ValidVersion(version string) bool {
	return len(version) <= 64 && neoforgeVersion.MatchString(version)
}

// CheckLine rejects a NeoForge version that is not of the Minecraft version's
// line. NeoForge 1.20.1 descends from Forge and is numbered 47.1.x; from
// 1.20.2 on the loader numbers itself after the Minecraft version.
func (neoforgeLoader) CheckLine(minecraft, version string) error {
	return model.CheckLoaderVersion(minecraft, version)
}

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

// ServerInstall describes a NeoForge server installation. Minecraft 1.20.1
// predates the neoforge artifact: its installer is the forge artifact with the
// version prefixed by the Minecraft version.
func (l neoforgeLoader) ServerInstall(minecraft, version, goos string) (ServerSpec, bool) {
	if !l.ValidVersion(version) {
		return ServerSpec{}, false
	}
	artifact, artifactVersion := model.LoaderNeoForge, version
	if minecraft == crossover {
		artifact, artifactVersion = "forge", minecraft+"-"+version
	}
	args := "unix_args.txt"
	if goos == "windows" {
		args = "win_args.txt"
	}
	return ServerSpec{
		Repo:          "https://maven.neoforged.net/releases",
		Group:         "net/neoforged",
		Artifact:      artifact,
		Version:       artifactVersion,
		InstallerName: artifact + "-" + artifactVersion + "-installer.jar",
		VersionDir:    path.Join("libraries", "net", "neoforged", artifact, artifactVersion),
		ArgsFile:      args,
	}, true
}
