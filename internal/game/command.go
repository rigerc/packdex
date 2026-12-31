package game

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/rigerc/packdex/internal/java"
	"github.com/rigerc/packdex/internal/launcher"
	"github.com/rigerc/packdex/internal/model"
)

// Names inside a game folder.
const (
	metaDir    = ".packdex"
	nativesDir = "natives"

	launcherName = "packdex"
)

// Join is where the game goes right after it started: a world of the game folder,
// by the name of its folder, or a server, as "host" or "host:port". The zero
// value is neither. Minecraft supports this since 1.20.
type Join struct{ World, Server string }

// LaunchQuery is everything the command line of the game is made of.
type LaunchQuery struct {
	Version  Version
	Player   Player
	Java     java.Java
	Settings model.JavaSettings // memory in MB and extra JVM flags, as for run server
	Dir      string             // the pack's game folder, absolute
	Join     Join               // World or Server, at most one; empty for neither
	System   System
	Environ  []string // of packdex; credentials are removed here
	// LauncherVersion is the version of packdex, which the game is told.
	LauncherVersion string
}

// Command starts the game. Args do not include the program.
type Command struct {
	Path string
	Args []string
	Dir  string
	Env  []string
}

// Build makes the command that starts the game. It reads and writes nothing.
func Build(q LaunchQuery) (Command, error) {
	none := Command{Path: "", Args: nil, Dir: "", Env: nil}
	if err := checkQuery(q); err != nil {
		return none, err
	}
	separator := ":"
	if q.System.OS == "windows" {
		separator = ";"
	}
	// The folders and jars end up in lists of paths, which the separator splits.
	for _, path := range append([]string{q.Dir, q.Version.Libraries}, q.Version.Classpath...) {
		if strings.Contains(path, separator) {
			return none, &model.Error{
				Code: model.CodeUnsafePath, Message: "Java cannot use a path with " + strconv.Quote(separator) + " in it: " + path,
				Hint: "Move it to a path without that character", Entries: nil, Err: nil,
			}
		}
	}

	features := map[string]bool{
		"is_quick_play_singleplayer": q.Join.World != "",
		"is_quick_play_multiplayer":  q.Join.Server != "",
	}
	values := map[string]string{
		"auth_player_name":      q.Player.Name,
		"auth_uuid":             q.Player.UUID,
		"auth_access_token":     "0", // there is no account
		"auth_xuid":             "",
		"clientid":              "",
		"user_type":             "legacy",
		"version_name":          q.Version.ID,
		"version_type":          q.Version.Type,
		"game_directory":        q.Dir,
		"assets_root":           q.Version.Assets,
		"assets_index_name":     q.Version.AssetIndex,
		"natives_directory":     filepath.Join(q.Dir, metaDir, nativesDir),
		"launcher_name":         launcherName,
		"launcher_version":      q.LauncherVersion,
		"classpath":             strings.Join(q.Version.Classpath, separator),
		"classpath_separator":   separator,
		"library_directory":     q.Version.Libraries,
		"quickPlaySingleplayer": q.Join.World,
		"quickPlayMultiplayer":  q.Join.Server,
	}

	jvm, err := Select(q.Version.JVM, q.System, features, values)
	if err != nil {
		return none, err
	}
	gameArgs, err := Select(q.Version.Game, q.System, features, values)
	if err != nil {
		return none, err
	}
	// Java uses the last value of an option given twice.
	args := append(memoryArgs(q.Settings), jvm...)
	args = append(append(args, q.Version.MainClass), gameArgs...)
	return Command{Path: q.Java.Path, Args: args, Dir: q.Dir, Env: launcher.CleanEnv(q.Environ)}, nil
}

func checkQuery(q LaunchQuery) error {
	problem := ""
	switch {
	case !filepath.IsAbs(q.Dir):
		problem = "the game folder is not an absolute path"
	case q.Java.Path == "":
		problem = "no Java was chosen"
	case q.Player.Name == "" || q.Player.UUID == "":
		problem = "there is no player"
	case q.Version.MainClass == "":
		problem = "the version has no main class"
	case q.Join.World != "" && q.Join.Server != "":
		return &model.Error{
			Code: model.CodeUsage, Message: "the game can join a world or a server, not both",
			Hint: "Give only one of them", Entries: nil, Err: nil,
		}
	default:
		return nil
	}
	return &model.Error{Code: model.CodeInternal, Message: "cannot start the game: " + problem, Hint: "", Entries: nil, Err: nil}
}

// memoryArgs are the options for the settings, as for a server: the starting
// heap, the maximum and the extra flags.
func memoryArgs(s model.JavaSettings) []string {
	var args []string
	if s.MinMemory != 0 {
		args = append(args, "-Xms"+strconv.Itoa(s.MinMemory)+"M")
	}
	if s.Memory != 0 {
		args = append(args, "-Xmx"+strconv.Itoa(s.Memory)+"M")
	}
	return append(args, s.Flags...)
}
