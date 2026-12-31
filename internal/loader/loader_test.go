package loader

import (
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func TestByName(t *testing.T) {
	if got := len(All()); got != 3 {
		t.Fatalf("All has %d loaders, want 3", got)
	}
	l, ok := ByName("neoforge")
	if !ok || l.Name() != "neoforge" || l.Display() != "NeoForge" {
		t.Fatalf("ByName(neoforge) = %v, %v", l, ok)
	}
	if _, ok := ByName("forge"); ok {
		t.Error("ByName(forge) exists")
	}
	if _, ok := ByName("NeoForge"); ok {
		t.Error("ByName is not case-sensitive")
	}
	if !Valid("neoforge") || Valid("forge") || Valid("") {
		t.Error("Valid disagrees with ByName")
	}
}

func TestNames(t *testing.T) {
	if got, want := Names(), `"neoforge", "fabric" or "quilt"`; got != want {
		t.Errorf("Names() = %s, want %s", got, want)
	}
	if got, want := Supported(), "NeoForge, Fabric or Quilt"; got != want {
		t.Errorf("Supported() = %s, want %s", got, want)
	}
}

func TestNeoForgeVersions(t *testing.T) {
	l, _ := ByName("neoforge")
	for _, version := range []string{"21.1.269", "20.4.80-beta", "26.1.0.0-alpha.2+snapshot-3", "1.0"} {
		if !l.ValidVersion(version) {
			t.Errorf("ValidVersion(%q) = false", version)
		}
	}
	for _, version := range []string{"", "21", "21.1.", "v21.1.269", "21..1", "21 1", "21.1.269 ", "1." + longVersion(65)} {
		if l.ValidVersion(version) {
			t.Errorf("ValidVersion(%q) = true", version)
		}
	}
	if got, want := l.VersionExample(), "21.1.269"; got != want {
		t.Errorf("VersionExample() = %q, want %q", got, want)
	}
}

// longVersion returns a version string of n characters.
func longVersion(n int) string {
	digits := make([]byte, 0, n)
	for range n {
		digits = append(digits, '9')
	}
	return string(digits)
}

func TestNeoForgeFileLoaders(t *testing.T) {
	l, _ := ByName("neoforge")
	tests := []struct {
		minecraft string
		want      []string
	}{
		{"", []string{"neoforge"}},
		{"1.21.1", []string{"neoforge"}},
		{"1.20.1", []string{"neoforge", "forge"}},
	}
	for _, tt := range tests {
		got := l.FileLoaders(tt.minecraft)
		if len(got) != len(tt.want) {
			t.Errorf("FileLoaders(%q) = %v, want %v", tt.minecraft, got, tt.want)
			continue
		}
		for i := range got {
			if got[i] != tt.want[i] {
				t.Errorf("FileLoaders(%q) = %v, want %v", tt.minecraft, got, tt.want)
			}
		}
	}
}

func TestNeoForgeServerInstall(t *testing.T) {
	l, _ := ByName("neoforge")
	si, ok := l.(ServerInstaller)
	if !ok {
		t.Fatal("neoforge does not implement ServerInstaller")
	}
	tests := []struct {
		minecraft, version, goos string
		want                     ServerSpec
	}{
		{
			"1.21.1", "21.1.269", "linux",
			ServerSpec{
				Repo: "https://maven.neoforged.net/releases", Group: "net/neoforged",
				Artifact: "neoforge", Version: "21.1.269",
				InstallerName: "neoforge-21.1.269-installer.jar",
				VersionDir:    "libraries/net/neoforged/neoforge/21.1.269",
				LaunchFile:    "libraries/net/neoforged/neoforge/21.1.269/unix_args.txt",
				Marker:        "libraries/net/neoforged/neoforge/21.1.269/.packdex-installed",
				Installed:     "21.1.269",
			},
		},
		{
			"1.21.1", "21.1.269", "windows",
			ServerSpec{
				Repo: "https://maven.neoforged.net/releases", Group: "net/neoforged",
				Artifact: "neoforge", Version: "21.1.269",
				InstallerName: "neoforge-21.1.269-installer.jar",
				VersionDir:    "libraries/net/neoforged/neoforge/21.1.269",
				LaunchFile:    "libraries/net/neoforged/neoforge/21.1.269/win_args.txt",
				Marker:        "libraries/net/neoforged/neoforge/21.1.269/.packdex-installed",
				Installed:     "21.1.269",
			},
		},
		{
			"1.20.1", "47.1.106", "linux",
			ServerSpec{
				Repo: "https://maven.neoforged.net/releases", Group: "net/neoforged",
				Artifact: "forge", Version: "1.20.1-47.1.106",
				InstallerName: "forge-1.20.1-47.1.106-installer.jar",
				VersionDir:    "libraries/net/neoforged/forge/1.20.1-47.1.106",
				LaunchFile:    "libraries/net/neoforged/forge/1.20.1-47.1.106/unix_args.txt",
				Marker:        "libraries/net/neoforged/forge/1.20.1-47.1.106/.packdex-installed",
				Installed:     "1.20.1-47.1.106",
			},
		},
	}
	for _, tt := range tests {
		got, ok := si.ServerInstall(tt.minecraft, tt.version, tt.goos)
		if !ok || got != tt.want {
			t.Errorf("ServerInstall(%q, %q, %q) = %+v, %v, want %+v", tt.minecraft, tt.version, tt.goos, got, ok, tt.want)
		}
	}
	for _, version := range []string{"", "not a version"} {
		if _, ok := si.ServerInstall("1.21.1", version, "linux"); ok {
			t.Errorf("ServerInstall accepts version %q", version)
		}
	}
}

func TestUnknownLoader(t *testing.T) {
	if _, err := Get("rift"); model.CodeOf(err) != model.CodeManifestInvalid {
		t.Errorf("Get: %v", err)
	}
	if _, err := Server("rift"); model.CodeOf(err) != model.CodeManifestInvalid {
		t.Errorf("Server: %v", err)
	}
	if got := Display("rift"); got != "rift" {
		t.Errorf("Display = %q", got)
	}
	if Checks("rift", "minecraft") || Checks(model.LoaderNeoForge, "fabricloader") || !Checks(model.LoaderNeoForge, "forge") {
		t.Error("Checks takes the IDs of the pack's loader only")
	}
	needs := map[string][]model.Requirement{"minecraft": {{Range: "[1.20]", Side: model.SideBoth}}}
	if got := CheckRequirements("1.21.1", model.Loader{Name: "rift", Version: "1"}, needs); got != nil {
		t.Errorf("CheckRequirements = %+v", got)
	}
}
