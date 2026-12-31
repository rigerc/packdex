package crash

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSuspectedModsInTestdata(t *testing.T) {
	for name, c := range map[string]struct {
		file     string
		suspects []string
		reasons  []string
	}{
		"neoforge runtime": {
			file:     "crash-neoforge-mod.txt",
			suspects: []string{"create (create-1.21.1-6.0.10.jar)"},
			reasons: []string{
				`Unexpected error: java.lang.NullPointerException: Cannot invoke "dev.isxander.yacl3.config.v2.api.ConfigClassHandler.instance()" because "this.handler" is null`,
				"Suspected mod: create (create-1.21.1-6.0.10.jar)",
			},
		},
		"neoforge loading report": {
			file:     "crash-neoforge-loading.txt",
			suspects: []string{"jei (jei-1.21.1-neoforge-19.76.1.484.jar)"},
			reasons: []string{
				"Mod jei requires mezz_config 0.6.10 or above, and below 1.0.0; Currently, mezz_config is not installed",
				"Suspected mod: jei (jei-1.21.1-neoforge-19.76.1.484.jar)",
			},
		},
		"forge loading": {
			file:     "crash-forge-loading.txt",
			suspects: []string{"create (create-0.5.1.f.jar)"},
			reasons: []string{
				"Mod create requires flywheel 0.6.10 or above; Currently, flywheel is not installed",
				"Suspected mod: create (create-0.5.1.f.jar)",
			},
		},
		"forge suspected mods line": {
			file:     "crash-forge-suspected.txt",
			suspects: []string{"oculus (oculus-mc1.20.1-1.8.0.jar)"},
			reasons: []string{
				`Ticking entity: java.lang.NullPointerException: Cannot invoke "net.minecraft.client.KeyMapping.consumeClick()" because "com.example.OculusClient.KEY" is null`,
				"Suspected mod: oculus (oculus-mc1.20.1-1.8.0.jar)",
			},
		},
		"fabric without mod data": {
			file:     "crash-fabric-no-mods.txt",
			suspects: nil,
			reasons:  []string{"Initializing game: java.lang.IllegalStateException: Unable to initialize SDL: wayland not available"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			data := Read("testdata", c.file)
			if data == "" {
				t.Fatalf("cannot read %s", c.file)
			}
			if got := SuspectedMods(data); !slices.Equal(got, c.suspects) {
				t.Errorf("suspects %q, want %q", got, c.suspects)
			}
			if got := Reasons(data); !slices.Equal(got, c.reasons) {
				t.Errorf("reasons %q, want %q", got, c.reasons)
			}
		})
	}
}

func TestSuspectedModsFormats(t *testing.T) {
	modList := "	Mod List: \n" +
		"		alpha-1.0.jar |Alpha |alpha |1.0 |Manifest: NOSIGNATURE\n" +
		"		beta-2.0.jar  |Beta  |beta  |2.0 |Manifest: NOSIGNATURE\n" +
		"		gamma-3.0.jar |Gamma |gamma |3.0 |Manifest: NOSIGNATURE\n" +
		"		watut-neoforge-1.21.0-1.2.7.jar |Watut |watut |1.2.7 |Manifest: NOSIGNATURE\n"
	for name, c := range map[string]struct {
		report string
		want   []string
	}{
		"suspected mods section": {
			report: "Description: Ticking entity\n\njava.lang.Error: boom\n\n-- Head --\nThread: Server thread\n" +
				"-- Suspected Mods --\nDetails:\n\tSuspected Mod: create (create-1.21.1-6.0.10.jar)\n\n-- System Details --\n" + modList,
			want: []string{"create (create-1.21.1-6.0.10.jar)"},
		},
		"suspected mods none": {
			report: "Description: x\n\njava.lang.Error: boom\n\n-- Head --\nSuspected Mods: None\n\n-- System Details --\nDetails:\n",
			want:   nil,
		},
		"jar marker only": {
			report: "Description: x\n\njava.lang.Error: boom\n\tat com.example.MyMod.tick(MyMod.java:1) ~[my-mod-1.0.jar%23123!/:?] {re:classloading}\n",
			want:   []string{"my-mod-1.0.jar"},
		},
		"jar marker mapped by mod list": {
			report: "Description: x\n\njava.lang.Error: boom\n\tat com.example.MyMod.tick(MyMod.java:1) ~[alpha-1.0.jar%23123!/:?] {re:classloading}\n" + modList,
			want:   []string{"alpha (alpha-1.0.jar)"},
		},
		"numbered jar marker and mod list": {
			report: "Description: x\n\njava.lang.Error: boom\n\tat TRANSFORMER/packmaster@1.0.1/com.packmaster.Tick.run(Tick.java:1) ~[%23128!/:?] {re:classloading}\n" + modList +
				"		main |Pack Master |packmaster |1.0.1 |Manifest: NOSIGNATURE\n",
			want: []string{"packmaster"},
		},
		"mixin handler on vanilla frame": {
			report: "Description: Rendering overlay\n\njava.lang.Error: shader\n" +
				"\tat TRANSFORMER/minecraft@1.21.1/net.minecraft.client.renderer.GameRenderer.handler$fci000$watut$onLoadShaders(GameRenderer.java:1) ~[client-1.21.1.jar%23309!/:?] {re:mixin,pl:mixin:APP:watut.mixins.json:ShaderMixin from mod watut}\n" +
				modList,
			want: []string{"watut (watut-neoforge-1.21.0-1.2.7.jar)"},
		},
		"fabric mixin error": {
			report: "Description: Initializing game\n\njava.lang.RuntimeException: boom\n" +
				"Caused by: org.spongepowered.asm.mixin.throwables.MixinApplyError: mymod.mixins.json:MyMixin from mod mymod: @Inject failed\n",
			want: []string{"mymod"},
		},
		"explicit suspects beat stack and cap": {
			report: "Description: x\n\njava.lang.Error: boom\n" +
				"\tat TRANSFORMER/gamma@1.0/a.B.c(B.java:1) ~[gamma-3.0.jar%231!/:?] {re:classloading}\n" +
				"\tat TRANSFORMER/delta@1.0/a.B.c(B.java:2) ~[delta-1.0.jar%232!/:?] {re:classloading}\n" +
				"\tat TRANSFORMER/epsilon@1.0/a.B.c(B.java:3) ~[epsilon-1.0.jar%233!/:?] {re:classloading}\n" +
				"\tat TRANSFORMER/zeta@1.0/a.B.c(B.java:4) ~[zeta-1.0.jar%234!/:?] {re:classloading}\n" +
				"-- Head --\nSuspected Mods: alpha (alpha), beta (beta)\n" +
				"\tat TRANSFORMER/alpha@1.0/a.B.c(B.java:5) ~[alpha-1.0.jar%235!/:?] {re:classloading}\n" + modList,
			want: []string{
				"alpha (alpha-1.0.jar)", "beta (beta-2.0.jar)", "gamma (gamma-3.0.jar)",
				"delta (delta-1.0.jar)", "epsilon (epsilon-1.0.jar)",
			},
		},
		"loader ids are not mods": {
			report: "Description: x\n\njava.lang.Error: boom\n-- Head --\n" +
				"Suspected Mods: Minecraft (minecraft), Forge (forge), Create (create)\n",
			want: []string{"create"},
		},
		"mod list alone names no suspect": {
			report: "Description: Ticking entity\n\njava.lang.NullPointerException: boom\n\tat net.minecraft.Foo.bar(Foo.java:1)\n" + modList,
			want:   nil,
		},
		"control characters and colour": {
			report: "Description: x\n\njava.lang.Error: boom\n-- MOD \x1b[31mcreate\x1b[0m --\nDetails:\n" +
				"\tMod file: /mods/\x1b[31mcreate-1.21.1-6.0.10.jar\x1b[0m\n" +
				"\tFailure message: \x1b[32mcreate\x1b[0m requires \x1b[33mflywheel\x1b[0m\n-- Head --\n" +
				"Suspected Mods: \x1b[31mcreate\x1b[0m (\x1b[32mcreate\x1b[0m)\x07\u202e\n",
			want: []string{"create (create-1.21.1-6.0.10.jar)"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := SuspectedMods(c.report)
			if !slices.Equal(got, c.want) {
				t.Errorf("got %q, want %q", got, c.want)
			}
			for _, entry := range got {
				if !utf8.ValidString(entry) || strings.ContainsAny(entry, "\x1b\x07\u202e") || strings.ContainsFunc(entry, func(r rune) bool { return r < ' ' }) {
					t.Errorf("unsafe entry %q", entry)
				}
			}
		})
	}
}

func TestReasonsKeepModLoadingFailure(t *testing.T) {
	data := Read("testdata", "crash-missing-dependency.txt")
	got := Reasons(data)
	if len(got) != 2 || !strings.Contains(got[0], "Mod jei requires mezz_config") ||
		got[1] != "Suspected mod: jei (jei-1.21.1-neoforge-19.76.1.484.jar)" {
		t.Errorf("got %q", got)
	}
	// A report with more reasons than maxReasons never grows past the cap.
	var many strings.Builder
	for i := range 30 {
		fmt.Fprintf(&many, "\tFailure Message: mod %d failed\n", i)
	}
	many.WriteString("-- Head --\nSuspected Mods: create (create)\n")
	if got := Reasons(many.String()); len(got) != maxReasons {
		t.Errorf("got %d reasons", len(got))
	}
}
