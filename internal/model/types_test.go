package model

import (
	"errors"
	"testing"
)

func TestEnums(t *testing.T) {
	if Modrinth.Counterpart() != CurseForge || CurseForge.Counterpart() != Modrinth || GitHub.Counterpart() != "" {
		t.Error("Counterpart")
	}
	if !SideBoth.On(SideServer) || !SideClient.On(SideClient) || SideClient.On(SideServer) {
		t.Error("On")
	}
	want := map[Type][2]string{TypeMod: {"mods", "mods"}, TypeResourcePack: {"resourcepacks", "resourcepacks"}, TypeShader: {"shaderpacks", "shaders"}}
	for _, kind := range Types() {
		if kind.Folder() != want[kind][0] || kind.Table() != want[kind][1] {
			t.Errorf("%s: %s %s", kind, kind.Folder(), kind.Table())
		}
	}
	if !Channel("").Allows(ChannelRelease) || Channel("").Allows(ChannelBeta) || !ChannelBeta.Allows(ChannelRelease) ||
		ChannelBeta.Allows(ChannelAlpha) || !ChannelAlpha.Allows(ChannelAlpha) {
		t.Error("Allows")
	}
	order := []Pairing{PairPending, PairNone, PairSize, PairManual, PairSHA1}
	for i := 1; i < len(order); i++ {
		if order[i-1].Strength() >= order[i].Strength() {
			t.Errorf("%s is not weaker than %s", order[i-1], order[i])
		}
	}
	if PairNone.Paired() || !PairSize.Paired() || PairSize.Exact() || !PairFingerprint.Exact() {
		t.Error("Paired or Exact")
	}
}

func TestError(t *testing.T) {
	cause := errors.New("cause")
	err := error(&Error{Code: CodeNetwork, Message: "m", Hint: "", Entries: nil, Err: cause})
	if err.Error() != "m: cause" || !errors.Is(err, cause) || CodeOf(err) != CodeNetwork || CodeOf(cause) != CodeInternal {
		t.Error(err)
	}
	if (&Error{Code: CodeUsage, Message: "m", Hint: "", Entries: nil, Err: nil}).Error() != "m" {
		t.Error("message without cause")
	}
}
