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
