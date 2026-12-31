package loader

import (
	"path"
	"regexp"

	"github.com/rigerc/packdex/internal/model"
)

// Fabric Loader and Quilt Loader versions such as 0.20.1 or 0.31.0-beta.9.
var fabricVersion = regexp.MustCompile(`^[0-9]{1,9}(\.[0-9]{1,9}){2}([-+][0-9A-Za-z]+([.+-][0-9A-Za-z]+)*)?$`)

// fabricReady is the dedicated server's own message with the log prefix of
// Fabric and Quilt. They name the logger only for messages of others, in
// parentheses before the text, so a mod or a chat message does not match.
var fabricReady = regexp.MustCompile(`^\[\d{2}:\d{2}:\d{2}\] \[Server thread/INFO\]: ` +
	`Done \(\d+(?:[.,]\d+)?s\)! For help, type "help"$`)

// The installers are pinned. Neither depends on the loader or game version, but
// a new Minecraft version can need a newer one; the live tests compare these
// with the newest.
const (
	FabricInstaller = "2.0.1"
	QuiltInstaller  = "0.15.1"
)

// semverRules are the ModRules that Fabric and Quilt share.
type semverRules struct{}

func (semverRules) Alias(_, _ string) string { return "" }

func (semverRules) Satisfies(version, rng string) (ok, readable bool) {
	return semverSatisfies(version, rng)
}

func (semverRules) ModSatisfies(version, rng string) (ok, readable bool) {
	return semverSatisfies(version, rng)
}

func (semverRules) CompareMods(a, b string) int { return compareSemver(a, b) }

// PicksNewest is false: the loaders solve for a set of versions that fits.
func (semverRules) PicksNewest() bool { return false }

func (semverRules) ValidVersion(version string) bool {
	return len(version) <= 64 && fabricVersion.MatchString(version)
}

// LaunchArgs makes Java headless: after a mod failure the loader would else open
// a window, even with --nogui, and wait for someone to close it.
func (semverRules) LaunchArgs(file string) []string {
	return []string{"-Djava.awt.headless=true", "-jar", file}
}

func (semverRules) ReadyLine() *regexp.Regexp { return fabricReady }

type fabricLoader struct{ semverRules }

func (fabricLoader) Name() string           { return model.LoaderFabric }
func (fabricLoader) Display() string        { return "Fabric" }
func (fabricLoader) ExportID() string       { return "fabric-loader" }
func (fabricLoader) VersionExample() string { return "0.20.1" }

func (fabricLoader) FileLoaders(string) []string { return []string{model.LoaderFabric} }

// Fallback is the stable version of 2026-12-30. Any Fabric Loader runs on every
// Minecraft version.
func (fabricLoader) Fallback(minecraft string) (string, bool) {
	return "0.20.1", model.CheckMinecraft(minecraft) == nil
}

func (fabricLoader) VersionedMods() map[string]string {
	return map[string]string{"fabricloader": "Fabric Loader"}
}

// ProvidedMods has mixinextras, which is nested in the loader.
func (fabricLoader) ProvidedMods() []string { return []string{"java", "mixinextras"} }

func (l fabricLoader) ServerInstall(minecraft, version, _ string) (ServerSpec, bool) {
	if !l.ValidVersion(version) {
		return ServerSpec{}, false
	}
	return ServerSpec{
		Repo: "https://maven.fabricmc.net", Group: "net/fabricmc", Artifact: "fabric-installer", Version: FabricInstaller,
		InstallerName: "fabric-installer-" + FabricInstaller + ".jar",
		VersionDir:    path.Join("libraries/net/fabricmc/fabric-loader", version),
		LaunchFile:    "fabric-server-launch.jar",
		Marker:        "libraries/.packdex-fabric",
		Installed:     minecraft + " " + version,
		Extra:         "server.jar",
	}, true
}

func (fabricLoader) InstallArgs(minecraft, version, dir string) []string {
	return []string{"server", "-dir", dir, "-mcversion", minecraft, "-loader", version, "-downloadMinecraft"}
}

type quiltLoader struct{ semverRules }

func (quiltLoader) Name() string           { return model.LoaderQuilt }
func (quiltLoader) Display() string        { return "Quilt" }
func (quiltLoader) ExportID() string       { return "quilt-loader" }
func (quiltLoader) VersionExample() string { return "0.30.2" }

// FileLoaders has fabric: Quilt Loader runs Fabric mods, and most mods for Quilt
// packs, Fabric API among them, only exist as such.
func (quiltLoader) FileLoaders(string) []string {
	return []string{model.LoaderQuilt, model.LoaderFabric}
}

// Fallback is the newest release of 2026-12-30.
func (quiltLoader) Fallback(minecraft string) (string, bool) {
	return "0.30.2", model.CheckMinecraft(minecraft) == nil
}

func (quiltLoader) VersionedMods() map[string]string {
	return map[string]string{"quilt_loader": "Quilt Loader"}
}

// ProvidedMods has fabricloader: Quilt Loader stands in for a version of it that
// only its own jar tells, so ranges for it cannot be checked.
func (quiltLoader) ProvidedMods() []string { return []string{"java", "mixinextras", "fabricloader"} }

func (l quiltLoader) ServerInstall(minecraft, version, _ string) (ServerSpec, bool) {
	if !l.ValidVersion(version) {
		return ServerSpec{}, false
	}
	return ServerSpec{
		Repo: "https://maven.quiltmc.org/repository/release", Group: "org/quiltmc", Artifact: "quilt-installer", Version: QuiltInstaller,
		InstallerName: "quilt-installer-" + QuiltInstaller + ".jar",
		VersionDir:    path.Join("libraries/org/quiltmc/quilt-loader", version),
		LaunchFile:    "quilt-server-launch.jar",
		Marker:        "libraries/.packdex-quilt",
		Installed:     minecraft + " " + version,
		Extra:         "server.jar",
	}, true
}

func (quiltLoader) InstallArgs(minecraft, version, dir string) []string {
	return []string{"install", "server", minecraft, version, "--install-dir=" + dir, "--download-server"}
}
