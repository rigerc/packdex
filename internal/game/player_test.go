package game

import (
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func TestOfflinePlayer(t *testing.T) {
	t.Parallel()
	got, err := OfflinePlayer("PackdexTest")
	if want := (Player{Name: "PackdexTest", UUID: "b94977b94b1b361b9bfec5da22f61d0f"}); err != nil || got != want {
		t.Errorf("%+v, %v", got, err)
	}
	for _, name := range []string{"abc", "a_b_c_d_e_f_g_16"} {
		if _, err := OfflinePlayer(name); err != nil {
			t.Errorf("%q: %v", name, err)
		}
	}
	for _, name := range []string{"", "ab", "seventeen_letters", "with space", "dash-ed", "ümlaut", "name\n", "${x}"} {
		if got, err := OfflinePlayer(name); model.CodeOf(err) != model.CodeUsage || got.UUID != "" {
			t.Errorf("%q: %+v, %v", name, got, err)
		}
	}
}
