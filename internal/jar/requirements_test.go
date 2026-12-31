package jar

import (
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

// ranges reads the ranges a jar requires, "" for one that accepts anything.
func ranges(path string) (map[string][]string, error) {
	m, err := Read(path, model.LoaderNeoForge)
	out := map[string][]string{}
	for id, needs := range m.Requires {
		for _, r := range needs {
			out[id] = append(out[id], r.Range)
		}
	}
	return out, err
}

func TestRequirements(t *testing.T) {
	neoforge := `modLoader="javafml"
[[mods]]
modId="main"
[[dependencies.main]]
modId="neoforge"
type="required"
versionRange="[21.1.65,)"
[[dependencies.main]]
modId="optionalFriend"
type="optional"
versionRange="[1,)"
[[dependencies.main]]
modId="built"
type="embedded"
versionRange="[1,)"
`
	forge := `[[mods]]
modId="old"
[[dependencies]]
modId="forge"
mandatory=true
versionRange="[47,)"
[[dependencies]]
modId="friend"
mandatory=false
versionRange="[1,)"
`
	placeholder := `[[dependencies.main]]
modId="neoforge"
versionRange="[${neo_version},)"
`
	noRange := `[[dependencies.main]]
modId="neoforge"
type="required"
`
	const main = "[[mods]]\nmodId=\"main\"\n"
	tests := []struct {
		name  string
		files map[string]string
		want  map[string][]string
	}{
		{name: "neoforge form", files: map[string]string{neoForgeToml: neoforge}, want: map[string][]string{"neoforge": {"[21.1.65,)"}}},
		{name: "forge form", files: map[string]string{forgeToml: forge}, want: map[string][]string{"forge": {"[47,)"}}},
		{name: "jar for both loaders", files: map[string]string{neoForgeToml: neoforge, forgeToml: forge}, want: map[string][]string{"neoforge": {"[21.1.65,)"}}},
		{name: "optional by owner", files: map[string]string{forgeToml: "[[dependencies.main]]\nmodId=\"forge\"\nmandatory=false # soft\nversionRange=\"[48,)\"\n"}, want: map[string][]string{}},
		{name: "mandatory by owner", files: map[string]string{forgeToml: "[[dependencies.main]]\nmodId=\"forge\"\nmandatory=true\nversionRange=\"[47,)\"\n"}, want: map[string][]string{"forge": {"[47,)"}}},
		{name: "placeholder says nothing", files: map[string]string{neoForgeToml: main + placeholder}, want: map[string][]string{"neoforge": {""}}},
		{name: "no range accepts anything", files: map[string]string{neoForgeToml: main + noRange}, want: map[string][]string{"neoforge": {""}}},
		{name: "owner that is not in the jar", files: map[string]string{neoForgeToml: "[[mods]]\nmodId=\"a\"\n" + placeholder}, want: map[string][]string{}},
		{name: "no metadata", files: map[string]string{"a.class": "x"}, want: map[string][]string{}},
		{
			name: "comment after the header",
			files: map[string]string{neoForgeToml: main + "[[dependencies.main]] #optional\nmodId=\"neoforge\"\ntype=\"required\"\nversionRange=\"[21.1.235,)\"\n" +
				"[[dependencies.main]]#optional\nmodId=\"linearbearing\"\ntype=\"required\"\nversionRange=\"[1.3.5,)\"\n" +
				"[[dependencies.\"main\"]]   # quoted owner\nmodId=\"quoted\"\ntype=\"required\"\n" +
				"[[dependencies.other]] #owned by a mod that is not in the jar\nmodId=\"stranger\"\ntype=\"required\"\n"},
			want: map[string][]string{"neoforge": {"[21.1.235,)"}, "linearbearing": {"[1.3.5,)"}, "quoted": {""}},
		},
		{
			name: "several owners may demand differently",
			files: map[string]string{neoForgeToml: `[[dependencies.one]]
modId="neoforge"
versionRange="[21.1,)"
[[dependencies.two]]
modId="neoforge"
versionRange="[21.1.65,)"
`},
			want: map[string][]string{"neoforge": {"[21.1,)", "[21.1.65,)"}},
		},
	}
	for _, tt := range tests {
		path := writeJar(t, zipOf(t, tt.files))
		got, err := ranges(path)
		if err != nil {
			t.Errorf("%s: %v", tt.name, err)
			continue
		}
		if len(got) != len(tt.want) {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
			continue
		}
		for id, want := range tt.want {
			if len(got[id]) != len(want) {
				t.Errorf("%s: %s = %v, want %v", tt.name, id, got[id], want)
			}
			for i := range want {
				if got[id][i] != want[i] {
					t.Errorf("%s: %s = %v, want %v", tt.name, id, got[id], want)
				}
			}
		}
	}
}

func TestRequirementsScannerError(t *testing.T) {
	// A line longer than the metadata limit makes the scan incomplete; the
	// error must surface so callers downgrade to a warning.
	big := strings.Repeat("x", 2<<20)
	path := writeJar(t, zipOf(t, map[string]string{neoForgeToml: "# " + big + "\n[[dependencies.main]]\nmodId=\"neoforge\"\nversionRange=\"[99,)\"\n"}))
	got, err := ranges(path)
	if err == nil {
		t.Fatal("an incomplete scan must be reported")
	}
	if got["neoforge"] != nil {
		t.Fatalf("an incomplete scan must not yield ranges: %v", got)
	}
}

func TestRequirementsBroken(t *testing.T) {
	path := writeJar(t, "not a jar")
	_, err := ranges(path)
	if err == nil {
		t.Fatal("a broken jar must be reported")
	}
}

func TestRequirementsTolerant(t *testing.T) {
	// Loaders accept some TOML that is not strict; ranges still come out.
	sloppy := `[[mods]]
modId = "main"
[[dependencies.main]]
modId = 'neoforge'
versionRange = "[21,)"] # comment
`
	path := writeJar(t, zipOf(t, map[string]string{neoForgeToml: sloppy}))
	got, err := ranges(path)
	if err != nil {
		t.Fatalf("%v", err)
	}
	if len(got["neoforge"]) != 1 || got["neoforge"][0] != "[21,)" {
		t.Fatalf("got %v", got["neoforge"])
	}
}

func TestRequirementSides(t *testing.T) {
	dep := func(side string) string {
		return "[[dependencies.main]]\nmodId=\"create\"\nversionRange=\"[6,)\"\nside=\"" + side + "\"\n"
	}
	got, err := Read(writeJar(t, zipOf(t, map[string]string{
		neoForgeToml: modOf("main", "1") + dep("CLIENT") + dep("SERVER") + dep("BOTH") + dep("BOTH") + "[[dependencies.main]]\nmodId=\"not an id\"\n",
	})), model.LoaderNeoForge)
	want := []model.Requirement{{Range: "[6,)", Side: model.SideClient}, {Range: "[6,)", Side: model.SideServer}, {Range: "[6,)", Side: model.SideBoth}}
	if err != nil || len(got.Requires) != 1 || !slices.Equal(got.Requires["create"], want) {
		t.Fatalf("got %+v, %v", got.Requires, err)
	}
}
