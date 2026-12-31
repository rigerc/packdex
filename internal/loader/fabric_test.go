package loader

import (
	"slices"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func TestFabricAndQuilt(t *testing.T) {
	for _, tt := range []struct {
		name, export, version, id string
		files                     []string
		launch, installer         string
		args                      []string
	}{
		{
			"fabric", "fabric-loader", "0.20.1", "fabricloader", []string{"fabric"},
			"fabric-server-launch.jar", "fabric-installer-" + FabricInstaller + ".jar",
			[]string{"server", "-dir", "/s", "-mcversion", "1.21.1", "-loader", "0.20.1", "-downloadMinecraft"},
		},
		{
			"quilt", "quilt-loader", "0.31.0-beta.9", "quilt_loader", []string{"quilt", "fabric"},
			"quilt-server-launch.jar", "quilt-installer-" + QuiltInstaller + ".jar",
			[]string{"install", "server", "1.21.1", "0.31.0-beta.9", "--install-dir=/s", "--download-server"},
		},
	} {
		l, err := Get(tt.name)
		if err != nil {
			t.Fatal(err)
		}
		if l.ExportID() != tt.export || !slices.Equal(l.FileLoaders("1.21.1"), tt.files) || l.PicksNewest() || l.Alias("1.21.1", "minecraft") != "" {
			t.Errorf("%s: facts", tt.name)
		}
		if err := CheckLine(tt.name, "1.21.1", tt.version); err != nil {
			t.Error(err)
		}
		for _, bad := range []string{"", "latest", "0.20", "21.1.1.1", "../x", "0.20.1 "} {
			if err := CheckLine(tt.name, "1.21.1", bad); model.CodeOf(err) != model.CodeManifestInvalid {
				t.Errorf("%s accepts %q: %v", tt.name, bad, err)
			}
		}
		if v, ok := l.Fallback("1.21.1"); !ok || !l.ValidVersion(v) || !l.ValidVersion(l.VersionExample()) {
			t.Errorf("%s: fallback %q", tt.name, v)
		}
		if _, ok := l.Fallback("1.19"); ok {
			t.Errorf("%s has a fallback for 1.19", tt.name)
		}
		if !Checks(tt.name, tt.id) || Checks(tt.name, "neoforge") {
			t.Errorf("%s: mod IDs", tt.name)
		}
		s, err := Server(tt.name)
		if err != nil {
			t.Fatal(err)
		}
		spec, ok := s.ServerInstall("1.21.1", tt.version, "linux")
		if !ok || spec.LaunchFile != tt.launch || spec.InstallerName != tt.installer || spec.Installed != "1.21.1 "+tt.version {
			t.Errorf("%s: %+v", tt.name, spec)
		}
		if _, ok := s.ServerInstall("1.21.1", "x", "linux"); ok {
			t.Errorf("%s installs version x", tt.name)
		}
		if got := s.InstallArgs("1.21.1", tt.version, "/s"); !slices.Equal(got, tt.args) {
			t.Errorf("%s: %q", tt.name, got)
		}
		if got := s.LaunchArgs("x.jar"); !slices.Equal(got, []string{"-Djava.awt.headless=true", "-jar", "x.jar"}) {
			t.Errorf("%s: %q", tt.name, got)
		}
		const done = `Done (0.616s)! For help, type "help"`
		for line, want := range map[string]bool{
			"[23:58:19] [Server thread/INFO]: " + done:            true,
			"[23:58:19] [Server thread/INFO]: (some-mod) " + done: false,
			"[23:58:19] [Server thread/INFO]: <Steve> " + done:    false,
			"[23:58:19] [main/INFO]: " + done:                     false,
			done:                                                  false,
		} {
			if s.ReadyLine().MatchString(line) != want {
				t.Errorf("%s: %q", tt.name, line)
			}
		}
	}
	// Quilt passes itself off as a Fabric Loader whose version only it knows.
	needs := map[string][]model.Requirement{"fabricloader": {{Range: ">=99", Side: model.SideBoth}}}
	if got := CheckRequirements("1.21.1", model.Loader{Name: "quilt", Version: "0.30.2"}, needs); len(got) != 0 {
		t.Errorf("quilt: %+v", got)
	}
	got := CheckRequirements("1.21.1", model.Loader{Name: "fabric", Version: "0.20.1"}, needs)
	if len(got) != 1 || got[0].Name != "Fabric Loader" || got[0].Have != "0.20.1" {
		t.Errorf("fabric: %+v", got)
	}
}
