package site

import (
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
)

func TestPackSettings(t *testing.T) {
	var m manifest.Manifest
	if got := packSettings(&m); got != nil {
		t.Fatalf("nothing is set: %+v", got)
	}
	m.Authors, m.License = []string{"Ann", "Bo"}, "MIT"
	m.AcceptMinecraft, m.ServerModsOnClient = []string{"1.21", "1.20.6"}, true
	m.Java.Client = model.JavaSettings{Memory: 6144, MinMemory: 512, Flags: []string{"-XX:+UseZGC", "-XX:+ZGenerational"}}
	m.Java.Server = model.JavaSettings{Memory: 0, MinMemory: 1536, Flags: []string{}}
	want := []Setting{
		{"Authors", "Ann and Bo", false},
		{"License", "MIT", false},
		{"Player memory", "6 GB, starting with 512 MB", false},
		{"Player JVM flags", "-XX:+UseZGC -XX:+ZGenerational", true},
		{"Server memory", "Starting with 1536 MB", false},
		{"Server JVM flags", "None", false},
		{"Also uses files for", "Minecraft 1.21 and 1.20.6", false},
		{"Server mods", "Also installed for players, for singleplayer", false},
	}
	if got := packSettings(&m); !slices.Equal(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

func TestRenderPackSettings(t *testing.T) {
	p := pageWith(mod("A"))
	lacks(t, render(t, p), "Pack settings", "recommended")
	p.Memory = 8192
	p.Settings = []Setting{{"Authors", "<b>Ann</b>", false}, {"Player JVM flags", "-XX:+UseZGC -XX:+A", true}}
	contains(t, render(t, p), "NeoForge 21.1.269, 8 GB of memory recommended", "<dt>Authors</dt><dd>&lt;b&gt;Ann&lt;/b&gt;</dd>",
		"<dt>Player JVM flags</dt><dd><code>-XX:&#43;UseZGC</code> <code>-XX:&#43;A</code> </dd>")
}

func TestFrontPageSettings(t *testing.T) {
	one, two := packOf("one"), packOf("two")
	lacks(t, renderFront(t, one, two), "Pack settings", `<th scope="row">License</th>`)
	one.Settings = []Setting{{"Player memory", "4 GB", false}}
	two.Settings = []Setting{{"License", "MIT", false}, {"Player memory", "8 GB", false}}
	out := renderFront(t, one, two)
	contains(t, out, `<tr><th scope="row">License</th><td></td><td></td></tr>`, "<dt>Player memory</dt><dd>4 GB</dd>", "<dt>Player memory</dt><dd>8 GB</dd>")
	lacks(t, out, `<th scope="row">Authors</th>`)
	if strings.Count(out, `<details class="pack-settings">`) != 2 {
		t.Error("each pack should have its settings")
	}
	lines := linesOf(t, out)[""]
	if got := lines[0].Facts[3:]; !slices.Equal(got, []string{notSet, "4 GB"}) {
		t.Errorf("one = %q", got)
	}
	if got := lines[1].Facts[3:]; !slices.Equal(got, []string{"MIT", "8 GB"}) {
		t.Errorf("two = %q", got)
	}
}
