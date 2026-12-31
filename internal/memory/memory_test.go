package memory

import (
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func TestEstimate(t *testing.T) {
	jars := func(mods int, size int64) Contents {
		return Contents{Mods: mods, JarBytes: size * mib, ResourcePackBytes: 0, Shaders: false}
	}
	for name, c := range map[string]struct {
		in             Contents
		client, server int
	}{
		"empty":     {in: jars(0, 0), client: 3072, server: 2048},
		"small":     {in: jars(18, 15), client: 3072, server: 2048},
		"72 mods":   {in: jars(72, 99), client: 3584, server: 2560},
		"149 mods":  {in: jars(149, 518), client: 5632, server: 4096},
		"297 mods":  {in: jars(297, 645), client: 7680, server: 5632},
		"376 mods":  {in: jars(376, 968), client: 9728, server: 6656},
		"shaders":   {in: Contents{Mods: 72, JarBytes: 99 * mib, ResourcePackBytes: 0, Shaders: true}, client: 4096, server: 2560},
		"textures":  {in: Contents{Mods: 72, JarBytes: 99 * mib, ResourcePackBytes: 500 * mib, Shaders: false}, client: 4096, server: 2560},
		"at most 1": {in: Contents{Mods: 72, JarBytes: 99 * mib, ResourcePackBytes: 9000 * mib, Shaders: false}, client: 4608, server: 2560},
	} {
		if got := Estimate(model.SideClient, c.in); got != c.client {
			t.Errorf("%s: client %d, want %d", name, got, c.client)
		}
		if got := Estimate(model.SideServer, c.in); got != c.server {
			t.Errorf("%s: server %d, want %d", name, got, c.server)
		}
	}
	if got := (Contents{Mods: 1, JarBytes: 1, ResourcePackBytes: 0, Shaders: false}).JarMiB(); got != 1 {
		t.Errorf("one byte is %d MiB", got)
	}
}

func TestEstimateNeverFalls(t *testing.T) {
	for _, side := range []model.Side{model.SideClient, model.SideServer} {
		last := 0
		for mods := range 500 {
			got := Estimate(side, Contents{Mods: mods, JarBytes: int64(mods) * 2 * mib, ResourcePackBytes: 0, Shaders: false})
			if got < last || got%step != 0 {
				t.Fatalf("%s with %d mods: %d after %d", side, mods, got, last)
			}
			last = got
		}
	}
}

func TestLimit(t *testing.T) {
	for total, want := range map[int]int{
		-1: 0, 0: 0, 512: 512, 4096: 2048, 8192: 5120, 16384: 12288, 31985: 23552, 65536: 49152,
	} {
		if got := Limit(total); got != want {
			t.Errorf("Limit(%d) = %d, want %d", total, got, want)
		}
	}
}
