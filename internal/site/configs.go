package site

import (
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/model"
)

const (
	// MaxSettings is the size of the largest config file that is read.
	MaxSettings = 256 << 10
	// maxShown is how much of a file, without its comments, the page can hold.
	maxShown = 32 << 10

	optionsFile = "options.txt"
	// noProject is the Project of a ConfigGroup that belongs to no mod.
	noProject = -1
)

// File is one file that a pack brings in files/.
type File struct {
	Path string     // in the game folder
	Side model.Side // where it is installed
	// Data is the content of a file that HasSettings, up to one byte more than
	// MaxSettings.
	Data []byte
}

// ConfigFile is a config file as the page shows it.
type ConfigFile struct {
	Path     string
	Side     model.Side
	Settings string // its lines without comments; "" if there are none to show
	Long     bool   // too long to show
}

// ConfigGroup is the config files of one mod.
type ConfigGroup struct {
	Project int // position in Page.Projects, or noProject
	Label   string
	Files   []ConfigFile
}

// HasSettings reports whether the page shows what is in a file: config files in a
// known text format. Quests are no settings, and showing them gives them away.
func HasSettings(file string) bool {
	fold := model.FoldPath(file)
	if !isConfig(file) || hidden(file) || strings.HasPrefix(fold, questFolder) {
		return false
	}
	for _, folder := range []string{"config/ftbquests/", "config/heracles/", "config/betterquesting/"} {
		if strings.HasPrefix(fold, folder) {
			return false
		}
	}
	return isSettingsFormat(fold)
}

func isSettingsFormat(file string) bool {
	switch strings.ToLower(path.Ext(file)) {
	case ".toml", ".json", ".json5", ".jsonc", ".properties", ".cfg", ".ini", ".conf", ".yaml", ".yml", ".txt":
		return true
	default:
		return false
	}
}

// isConfig tells config files from scripts, data packs and whatever else a pack
// brings.
func isConfig(file string) bool {
	folder, _, below := strings.Cut(model.FoldPath(file), "/")
	if !below {
		return folder == optionsFile || isSettingsFormat(folder) && path.Ext(folder) != ".txt"
	}
	return folder == "config" || folder == "defaultconfigs" || folder == "serverconfig"
}

func newConfigFile(f File) ConfigFile {
	out := ConfigFile{Path: f.Path, Side: f.Side, Settings: "", Long: false}
	if !HasSettings(f.Path) || !utf8.Valid(f.Data) || slices.Contains(f.Data, 0) {
		// A cut can be in the middle of a letter, so length comes first.
		out.Long = len(f.Data) > MaxSettings
		return out
	}
	text := settingsOf(f.Path, string(f.Data))
	if len(f.Data) > MaxSettings || len(text) > maxShown {
		out.Long = true
		return out
	}
	out.Settings = text
	return out
}

// settingsOf leaves out empty lines, and lines that only hold a comment. These
// mostly are the documentation of the mod, and longer than the settings.
func settingsOf(file, text string) string {
	text = strings.ReplaceAll(strings.TrimPrefix(text, "\ufeff"), "\r\n", "\n")
	comments := commentMarks(file)
	// Inside a value over several lines, such a line can be part of the value.
	if strings.Contains(text, `"""`) || strings.Contains(text, "'''") || strings.Contains(text, "\\\n") {
		comments = nil
	}
	var out []string
	for line := range strings.SplitSeq(text, "\n") {
		start := strings.TrimSpace(line)
		if start == "" || slices.ContainsFunc(comments, func(mark string) bool { return strings.HasPrefix(start, mark) }) {
			continue
		}
		out = append(out, strings.TrimRightFunc(line, unicode.IsSpace))
	}
	return strings.Join(out, "\n")
}

func commentMarks(file string) []string {
	switch strings.ToLower(path.Ext(file)) {
	case ".toml":
		return []string{"#"}
	case ".properties":
		return []string{"#", "!"}
	case ".cfg", ".ini":
		return []string{"#", ";"}
	case ".conf":
		return []string{"#", "//"}
	case ".json", ".json5", ".jsonc":
		return []string{"//"}
	default: // YAML has text blocks without a mark at their end
		return nil
	}
}

// configOwners finds the mod that a config file is for.
type configOwners struct{ ids, keys map[string][]string }

func newConfigOwners(l *lock.Lock) configOwners {
	out := configOwners{ids: map[string][]string{}, keys: map[string][]string{}}
	add := func(to map[string][]string, name, key string) {
		if name = plainName(name); name != "" && !slices.Contains(to[name], key) {
			to[name] = append(to[name], key)
		}
	}
	for key, e := range l.Entries {
		if e.Type != model.TypeMod {
			continue
		}
		add(out.keys, key, key)
		for id := range e.Mods {
			add(out.ids, id, key)
		}
	}
	return out
}

// find returns the key of the one mod whose ID is in the path, or else whose key
// is. A folder counts before what is in it. If several mods fit, none is named.
func (o configOwners) find(file string) (string, bool) {
	names := configNames(file)
	for _, owners := range []map[string][]string{o.ids, o.keys} {
		for _, name := range names {
			if keys := owners[name]; len(keys) > 0 {
				return keys[0], len(keys) == 1
			}
		}
	}
	return "", false
}

// configNames lists the names in a path that can be a mod's: each folder and the
// file, each first in full and then without endings such as "-client".
func configNames(file string) []string {
	parts := strings.Split(file, "/")
	last := len(parts) - 1
	parts[last] = strings.TrimSuffix(parts[last], path.Ext(parts[last]))
	if last > 0 {
		parts = parts[1:]
	}
	var out []string
	for _, part := range parts {
		tokens := words(strings.ToLower(part))
		for len(tokens) > 0 {
			out = append(out, strings.Join(tokens, ""))
			if !slices.Contains([]string{"common", "client", "server", "startup", "config", "settings", "options", "mixins"}, tokens[len(tokens)-1]) {
				break
			}
			tokens = tokens[:len(tokens)-1]
		}
	}
	return out
}

func plainName(name string) string { return strings.Join(words(strings.ToLower(name)), "") }

// ofTheGame reports whether a config file is Minecraft's or the loader's own.
func ofTheGame(file, loaderName string) bool {
	if model.FoldPath(file) == optionsFile {
		return true
	}
	names := configNames(file)
	return slices.Contains(names, loaderName) || slices.Contains(names, "fml")
}

// groupConfigs puts the config files under their mods, in the order of the
// projects, then those of the game, then those without a mod. places has the
// position of each entry.
func groupConfigs(files []File, l *lock.Lock, projects []Project, places map[string]int) []ConfigGroup {
	owners := newConfigOwners(l)
	mods := map[int][]ConfigFile{}
	var game, others []ConfigFile
	for _, f := range files {
		file := newConfigFile(f)
		if key, ok := owners.find(f.Path); ok {
			mods[places[key]] = append(mods[places[key]], file)
		} else if ofTheGame(f.Path, l.Loader.Name) {
			game = append(game, file)
		} else {
			others = append(others, file)
		}
	}
	var out []ConfigGroup
	for at, p := range projects {
		if len(mods[at]) > 0 {
			out = append(out, ConfigGroup{Project: at, Label: p.Name, Files: mods[at]})
		}
	}
	if len(game) > 0 {
		out = append(out, ConfigGroup{Project: noProject, Label: "Minecraft and " + loader.Display(l.Loader.Name), Files: game})
	}
	if len(others) > 0 {
		label := "Not matched to a mod"
		if len(out) == 0 {
			label = "All config files"
		}
		out = append(out, ConfigGroup{Project: noProject, Label: label, Files: others})
	}
	return out
}
