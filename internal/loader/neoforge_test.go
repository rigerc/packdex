package loader

import (
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func TestNeoForgeLine(t *testing.T) {
	for minecraft, want := range map[string]string{
		"1.20.1": "47.1", "1.20.2": "20.2", "1.20.4": "20.4", "1.20.6": "20.6",
		"1.21": "21.0", "1.21.0": "21.0", "1.21.1": "21.1", "1.21.10": "21.10",
		"26.1": "26.1.0", "26.1.2": "26.1.2",
	} {
		got, err := neoforgeLine(minecraft)
		if err != nil || got != want {
			t.Errorf("neoforgeLine(%q) = %q, %v; want %q", minecraft, got, err, want)
		}
	}
	for _, v := range []string{"", "1.20", "1.19.4", "24w14a", "2.0", "1.20.1x"} {
		if _, err := neoforgeLine(v); model.CodeOf(err) != model.CodeManifestInvalid {
			t.Errorf("neoforgeLine(%q) = %v", v, err)
		}
	}
}

func TestCheckLine(t *testing.T) {
	for _, pair := range [][2]string{
		{"1.20.1", "47.1.106"}, {"1.20.1", "47.1.106-beta"}, {"1.20.2", "20.2.86"}, {"1.20.4", "20.4.247"},
		{"1.21", "21.0.167"}, {"1.21.1", "21.1.269"}, {"1.21.8", "21.8.57"},
		{"26.1", "26.1.0.0"}, {"26.1.2", "26.1.2.130"},
	} {
		if err := CheckLine(model.LoaderNeoForge, pair[0], pair[1]); err != nil {
			t.Errorf("CheckLine(%q, %q): %v", pair[0], pair[1], err)
		}
	}
	for _, pair := range [][2]string{
		{"1.21.1", "20.6.88"}, {"1.21.1", "21.0.167"}, {"1.21.1", "21.2.1-beta"},
		{"1.20.1", "21.1.269"}, {"26.1", "21.1.269"}, {"26.1", "26.1.2.130"}, {"26.1.1", "26.1.2.130"}, {"26.1.2", "26.1.2"},
		{"1.21.1", ""}, {"1.21.1", "latest"}, {"1.21.1", "21.1"}, {"1.21.1", "21.1.269.0.1"},
		{"1.21.1", "21.1.x"}, {"1.19.2", "43.0.0"},
	} {
		if err := CheckLine(model.LoaderNeoForge, pair[0], pair[1]); model.CodeOf(err) != model.CodeManifestInvalid {
			t.Errorf("CheckLine(%q, %q) = %v", pair[0], pair[1], err)
		}
	}
}
