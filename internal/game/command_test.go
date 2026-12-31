package game

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/java"
	"github.com/rigerc/packdex/internal/model"
)

func plain(values ...string) Argument { return Argument{Values: values, Rules: nil} }

func onFeature(feature string, values ...string) Argument {
	return Argument{Values: values, Rules: []Rule{
		{Allow: true, OS: "", Arch: "", Versioned: false, Features: map[string]bool{feature: true}},
	}}
}

func testQuery(t *testing.T) LaunchQuery {
	t.Helper()
	root := t.TempDir()
	lib := filepath.Join(root, "libraries")
	return LaunchQuery{
		Version: Version{
			ID: "neoforge-21.1.219", Minecraft: "1.21.1", Type: "release", MainClass: "cpw.mods.Main", JavaMajor: 21,
			AssetIndex: "17",
			JVM: []Argument{
				{Values: []string{"-XstartOnFirstThread"}, Rules: []Rule{on("osx")}},
				plain("-Djava.library.path=${natives_directory}", "-Dbrand=${launcher_name}/${launcher_version}"),
				plain("-cp", "${classpath}"),
				plain("-p", "${library_directory}/a.jar${classpath_separator}${library_directory}/b.jar"),
				plain("-DignoreList=${version_name}.jar"),
			},
			Game: []Argument{
				plain("--username", "${auth_player_name}", "--uuid", "${auth_uuid}", "--accessToken", "${auth_access_token}"),
				plain("--clientId", "${clientid}", "--xuid", "${auth_xuid}", "--userType", "${user_type}"),
				plain("--version", "${version_name}", "--versionType", "${version_type}"),
				plain("--gameDir", "${game_directory}", "--assetsDir", "${assets_root}", "--assetIndex", "${assets_index_name}"),
				onFeature("is_demo_user", "--demo"),
				onFeature("has_quick_plays_support", "--quickPlayPath", "${quickPlayPath}"),
				onFeature("is_quick_play_singleplayer", "--quickPlaySingleplayer", "${quickPlaySingleplayer}"),
				onFeature("is_quick_play_multiplayer", "--quickPlayMultiplayer", "${quickPlayMultiplayer}"),
				onFeature("is_quick_play_realms", "--quickPlayRealms", "${quickPlayRealms}"),
			},
			Classpath: []string{filepath.Join(lib, "a.jar"), filepath.Join(root, "client.jar")},
			Libraries: lib, Assets: filepath.Join(root, "assets"),
		},
		Player:   Player{Name: "Steve", UUID: "0123"},
		Java:     java.Java{Path: filepath.Join(root, "bin", "java"), Major: 21, Version: "21.0.1"},
		Settings: model.JavaSettings{Memory: 4096, MinMemory: 512, Flags: []string{"-XX:+UseZGC", "-Dx=${not_filled}"}},
		Dir:      filepath.Join(root, "my game"),
		Join:     Join{World: "", Server: ""},
		System:   System{OS: "linux", Arch: "x86_64"},
		Environ: []string{
			"DISPLAY=:1", "WAYLAND_DISPLAY=wayland-0", "SDL_VIDEODRIVER=x11",
			"CURSEFORGE_API_KEY=a", "MODDEX_TOKEN=b", "github_token=c", "MODRINTH_TOKEN=d",
		},
		LauncherVersion: "1.2.3",
	}
}

func TestBuild(t *testing.T) {
	t.Parallel()
	q := testQuery(t)
	v := q.Version
	want := []string{
		"-Xms512M", "-Xmx4096M", "-XX:+UseZGC", "-Dx=${not_filled}",
		"-Djava.library.path=" + filepath.Join(q.Dir, ".packdex", "natives"), "-Dbrand=packdex/1.2.3",
		"-cp", v.Classpath[0] + ":" + v.Classpath[1],
		"-p", v.Libraries + "/a.jar:" + v.Libraries + "/b.jar",
		"-DignoreList=neoforge-21.1.219.jar",
		"cpw.mods.Main",
		"--username", "Steve", "--uuid", "0123", "--accessToken", "0",
		"--clientId", "", "--xuid", "", "--userType", "legacy",
		"--version", "neoforge-21.1.219", "--versionType", "release",
		"--gameDir", q.Dir, "--assetsDir", v.Assets, "--assetIndex", "17",
	}
	got, err := Build(q)
	if err != nil {
		t.Fatal(err)
	}
	if got.Path != q.Java.Path || got.Dir != q.Dir || !slices.Equal(got.Args, want) {
		t.Errorf("%q in %q:\n%q\nwant\n%q", got.Path, got.Dir, got.Args, want)
	}
	if env := []string{"DISPLAY=:1", "WAYLAND_DISPLAY=wayland-0", "SDL_VIDEODRIVER=x11"}; !slices.Equal(got.Env, env) {
		t.Errorf("environment %q", got.Env)
	}

	for join, added := range map[Join][]string{
		{World: "New World", Server: ""}:   {"--quickPlaySingleplayer", "New World"},
		{World: "", Server: "[::1]:25565"}: {"--quickPlayMultiplayer", "[::1]:25565"},
	} {
		q.Join = join
		got, err := Build(q)
		if err != nil || !slices.Equal(got.Args, append(slices.Clone(want), added...)) {
			t.Errorf("%+v: %q, %v", join, got.Args, err)
		}
	}

	q.Join, q.Settings, q.Environ = Join{World: "", Server: ""}, model.JavaSettings{Memory: 0, MinMemory: 0, Flags: nil}, nil
	got, err = Build(q)
	if err != nil || !slices.Equal(got.Args, want[4:]) || got.Env == nil {
		t.Errorf("without settings: %q, %#v, %v", got.Args, got.Env, err)
	}

	q.System.OS = "windows"
	q.Version.Libraries, q.Version.Classpath = "lib", []string{"a.jar", "b.jar"}
	if filepath.IsAbs(q.Dir) && !strings.Contains(q.Dir, ";") {
		got, err = Build(q)
		if err != nil || !slices.Contains(got.Args, "a.jar;b.jar") {
			t.Errorf("windows: %q, %v", got.Args, err)
		}
	}
}

func TestBuildRefuses(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change func(*LaunchQuery)
		code   model.Code
		text   string
	}{
		"unknown in JVM":  {func(q *LaunchQuery) { q.Version.JVM = []Argument{plain("${nope}")} }, model.CodePlatform, `"nope"`},
		"unknown in game": {func(q *LaunchQuery) { q.Version.Game = []Argument{plain("${other}")} }, model.CodePlatform, `"other"`},
		"both joins":      {func(q *LaunchQuery) { q.Join = Join{World: "a", Server: "b"} }, model.CodeUsage, "not both"},
		"relative folder": {func(q *LaunchQuery) { q.Dir = "game" }, model.CodeInternal, "absolute"},
		"no Java":         {func(q *LaunchQuery) { q.Java.Path = "" }, model.CodeInternal, "Java"},
		"no player":       {func(q *LaunchQuery) { q.Player.UUID = "" }, model.CodeInternal, "player"},
		"no main class":   {func(q *LaunchQuery) { q.Version.MainClass = "" }, model.CodeInternal, "main class"},
		"separator in jar": {
			func(q *LaunchQuery) { q.Version.Classpath = []string{"/a:b/c.jar"} }, model.CodeUnsafePath, "/a:b/c.jar",
		},
		"separator in libraries": {func(q *LaunchQuery) { q.Version.Libraries = "/l:x" }, model.CodeUnsafePath, "/l:x"},
		"separator in folder":    {func(q *LaunchQuery) { q.Dir += ":x" }, model.CodeUnsafePath, "my game:x"},
	} {
		q := testQuery(t)
		c.change(&q)
		got, err := Build(q)
		if model.CodeOf(err) != c.code || !strings.Contains(err.Error(), c.text) || got.Path != "" {
			t.Errorf("%s: %v", name, err)
		}
	}
}
