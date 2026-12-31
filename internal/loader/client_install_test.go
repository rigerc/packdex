package loader

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func TestClientInstall(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		minecraft, version, profile, installer, option string
	}{
		"1.21.1": {"1.21.1", "21.1.219", "neoforge-21.1.219", "neoforge-21.1.219-installer.jar", "--install-client"},
		"1.20.1": {
			"1.20.1", "47.1.106", "1.20.1-forge-47.1.106", "forge-1.20.1-47.1.106-installer.jar", "--installClient",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			client, err := ClientSide(model.LoaderNeoForge)
			if err != nil {
				t.Fatal(err)
			}
			spec, ok := client.ClientInstall(c.minecraft, c.version)
			if !ok || spec.ProfileID != c.profile || spec.InstallerName != c.installer {
				t.Errorf("ClientInstall = %+v, %v", spec, ok)
			}
			if got := client.ClientArgs(c.minecraft, c.version, "dir"); !slices.Equal(got, []string{c.option, "dir"}) {
				t.Errorf("ClientArgs = %q", got)
			}
		})
	}
	if _, ok := (neoforgeLoader{}).ClientInstall("1.21.1", "../x"); ok {
		t.Error("a version that is not one was accepted")
	}
}

func TestClientSideRefused(t *testing.T) {
	t.Parallel()
	for _, name := range []string{model.LoaderFabric, model.LoaderQuilt, "rift"} {
		_, err := ClientSide(name)
		var e *model.Error
		if !errors.As(err, &e) {
			t.Fatalf("ClientSide(%q) = %v", name, err)
		}
		if name != "rift" && (e.Code != model.CodeUsage || !strings.Contains(e.Hint, "packdex launcher link")) {
			t.Errorf("ClientSide(%q) = %s, %q", name, e.Code, e.Hint)
		}
	}
}
