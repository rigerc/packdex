package resolve

import (
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

func rel(id, version, minecraft, loader string, channel model.Channel, when int) platform.Release {
	var r platform.Release
	r.File.FileID, r.Version, r.Channel, r.Published = id, version, channel, day(when)
	r.Minecraft, r.Loaders = []string{minecraft}, []string{loader}
	return r
}

func TestChooseRelease(t *testing.T) {
	rs := []platform.Release{
		rel("9", "1.0", mc, "neoforge", model.ChannelRelease, 1),
		rel("10", "1.0b", mc, "neoforge", model.ChannelRelease, 1),
		rel("11", "1.1-beta", mc, "neoforge", model.ChannelBeta, 3),
		rel("12", "1.2-alpha", mc, "neoforge", model.ChannelAlpha, 4),
		rel("13", "2.0", mc, "fabric", model.ChannelRelease, 9),
		rel("14", "3.0", "1.21.4", "neoforge", model.ChannelRelease, 9),
		rel("15", "dup", mc, "neoforge", model.ChannelRelease, 1),
		rel("16", "dup", mc, "neoforge", model.ChannelRelease, 1),
		rel("20", "n-old", "1.20.1", "neoforge", model.ChannelRelease, 1),
		rel("21", "f-new", "1.20.1", "forge", model.ChannelRelease, 5),
		rel("22", "f-only", "1.20.4", "forge", model.ChannelRelease, 5),
		rel("23", "f-pin", "1.20.1", "forge", model.ChannelBeta, 1),
	}
	tests := []struct {
		name string
		rule Rule
		want string
		code model.Code
		text []string
	}{
		{name: "newest release, numeric tie break", rule: Rule{Minecraft: mc, Loader: "neoforge", Type: model.TypeMod, Channel: "", Pin: ""}, want: "16", code: "", text: nil},
		{name: "beta", rule: Rule{Minecraft: mc, Loader: "neoforge", Type: model.TypeMod, Channel: model.ChannelBeta, Pin: ""}, want: "11", code: "", text: nil},
		{name: "alpha", rule: Rule{Minecraft: mc, Loader: "neoforge", Type: model.TypeMod, Channel: model.ChannelAlpha, Pin: ""}, want: "12", code: "", text: nil},
		{name: "pin ignores channel", rule: Rule{Minecraft: mc, Loader: "neoforge", Type: model.TypeMod, Channel: "", Pin: "1.2-alpha"}, want: "12", code: "", text: nil},
		{name: "pin by ID", rule: Rule{Minecraft: mc, Loader: "neoforge", Type: model.TypeMod, Channel: "", Pin: "15"}, want: "15", code: "", text: nil},
		{name: "pin matches nothing", rule: Rule{Minecraft: mc, Loader: "neoforge", Type: model.TypeMod, Channel: "", Pin: "3.0"}, want: "", code: model.CodeNoVersion, text: []string{"1.0b"}},
		{name: "pin matches several", rule: Rule{Minecraft: mc, Loader: "neoforge", Type: model.TypeMod, Channel: "", Pin: "dup"}, want: "", code: model.CodeAmbiguous, text: []string{"id 15", "id 16"}},
		{name: "1.20.1 puts neoforge first", rule: Rule{Minecraft: "1.20.1", Loader: "neoforge", Type: model.TypeMod, Channel: "", Pin: ""}, want: "20", code: "", text: nil},
		{name: "1.20.1 accepts forge", rule: Rule{Minecraft: "1.20.1", Loader: "neoforge", Type: model.TypeMod, Channel: "", Pin: "f-pin"}, want: "23", code: "", text: nil},
		{name: "forge nowhere else", rule: Rule{Minecraft: "1.20.4", Loader: "neoforge", Type: model.TypeMod, Channel: "", Pin: ""}, want: "", code: model.CodeNoVersion, text: []string{"1.20.4 (forge)", "1.20.1 (forge, neoforge)"}},
		{name: "resource packs ignore loaders", rule: Rule{Minecraft: mc, Loader: "neoforge", Type: model.TypeResourcePack, Channel: "", Pin: ""}, want: "13", code: "", text: nil},
		{name: "only unstable", rule: Rule{Minecraft: "1.19", Loader: "neoforge", Type: model.TypeMod, Channel: "", Pin: ""}, want: "", code: model.CodeNoVersion, text: []string{"1.20.1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Input order must not matter.
			for range 2 {
				got, err := ChooseRelease(rs, tt.rule)
				if tt.code != "" {
					if model.CodeOf(err) != tt.code {
						t.Fatalf("err = %v", err)
					}
					for _, s := range tt.text {
						if !strings.Contains(err.Error(), s) {
							t.Fatalf("error %q lacks %q", err, s)
						}
					}
				} else if err != nil || got.File.FileID != tt.want {
					t.Fatalf("got %s, %v; want %s", got.File.FileID, err, tt.want)
				}
				slices.Reverse(rs)
			}
		})
	}
}

func TestFilterFor(t *testing.T) {
	tests := []struct {
		typ       model.Type
		minecraft string
		loaders   []string
	}{
		{typ: model.TypeMod, minecraft: mc, loaders: []string{"neoforge"}},
		{typ: model.TypeMod, minecraft: "1.20.1", loaders: []string{"neoforge", "forge"}},
		{typ: model.TypeShader, minecraft: mc, loaders: nil},
	}
	for _, tt := range tests {
		got := FilterFor(tt.typ, tt.minecraft, "neoforge")
		if got.Minecraft != tt.minecraft || !slices.Equal(got.Loaders, tt.loaders) {
			t.Errorf("FilterFor(%s, %s) = %+v", tt.typ, tt.minecraft, got)
		}
	}
}
