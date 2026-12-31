package pkgio

import (
	"fmt"
	"os"
	"slices"

	"github.com/rigerc/packdex/internal/gameopts"
	"github.com/rigerc/packdex/internal/model"
)

const (
	yosbrOptions    = "config/yosbr/options.txt"
	defaultOptions  = "config/defaultoptions/options.txt"
	defaultBindings = "config/defaultoptions/keybindings.txt"
)

// Mod IDs of the mods that give a player the pack's options only when they have
// none, by Modrinth project. An imported jar that was never read has no mod IDs.
var optionsMods = map[string]string{
	"WwbubTsV": "yosbr",
	"1Q1Lbl0G": "yosbr", // the NeoForge port
	"WEg59z5b": "defaultoptions",
}

// optionsMod names the mod of this kind that every player of the pack has, or "".
func optionsMod(items []item) string {
	found := map[string]bool{}
	for _, it := range items {
		if it.entry.Type != model.TypeMod || !it.side.On(model.SideClient) || it.rule.Optional {
			continue
		}
		for id := range it.entry.Mods {
			found[id] = true
		}
		if id, ok := optionsMods[it.entry.Files[model.Modrinth].ProjectID]; ok {
			found[id] = true
		}
	}
	for _, id := range []string{"defaultoptions", "yosbr"} {
		if found[id] {
			return id
		}
	}
	return ""
}

// routeOptions moves options.txt to where a mod of the pack takes it from, since
// launchers may replace the player's own file when they update a pack.
func routeOptions(o ExportOptions, p *plan, report *Report) error {
	if o.Target == TargetServer || o.Target == TargetPackdex {
		return nil
	}
	find := func(rel string) (localFile, bool) {
		for _, side := range []string{"client", "common"} {
			for _, f := range p.files[side] {
				if model.FoldPath(f.rel) == model.FoldPath(rel) {
					return f, true
				}
			}
		}
		return localFile{}, false
	}
	source, ok := find(gameopts.Filename)
	if !ok {
		return nil
	}
	info, err := os.Stat(source.abs)
	if err != nil {
		return fmt.Errorf("read options.txt: %w", err)
	}
	if info.Size() > gameopts.MaxSize {
		return failf(model.CodeConflict, "", "options.txt in files/ is too large for an options file")
	}
	data, err := os.ReadFile(source.abs)
	if err != nil {
		return fmt.Errorf("read options.txt: %w", err)
	}
	warn := func(code model.Code, message string) {
		report.Warnings = append(report.Warnings, model.Warning{Code: code, Message: message, Entries: nil})
	}
	// Default Options reads key bindings from a file that has no version.
	mod := optionsMod(p.items)
	var moved []localFile
	switch mod {
	case "yosbr":
		moved = []localFile{{rel: yosbrOptions, abs: source.abs, data: nil, exec: false}}
	case "defaultoptions":
		settings, bindings := gameopts.Split(data)
		if len(settings) > 0 {
			moved = append(moved, localFile{rel: defaultOptions, abs: "", data: settings, exec: false})
		}
		if len(bindings) > 0 {
			moved = append(moved, localFile{rel: defaultBindings, abs: "", data: bindings, exec: false})
		}
	default:
		add := "yosbr"
		if o.Manifest.Loader.Name == model.LoaderNeoForge {
			add = "default-options"
		}
		warn(WarnOptions, "launchers may replace the player's options.txt when they update the pack; packdex add "+add+" prevents it")
	}
	for _, f := range moved {
		if _, taken := find(f.rel); taken {
			warn(WarnOptions, "files/ has both options.txt and "+f.rel+", so launchers may replace the player's options.txt; keep only options.txt")
			moved = nil
			break
		}
	}
	if gameopts.NoVersion(data) && (mod != "defaultoptions" || moved == nil) {
		warn(gameopts.WarnNoVersion, "options.txt has key bindings but no version line, so Minecraft ignores all of it; "+gameopts.VersionHint)
	}
	if moved == nil {
		return nil
	}
	for _, side := range []string{"client", "common"} {
		p.files[side] = slices.DeleteFunc(p.files[side], func(f localFile) bool {
			return model.FoldPath(f.rel) == model.FoldPath(gameopts.Filename)
		})
	}
	p.files["client"] = append(p.files["client"], moved...)
	return nil
}
