package crash

import (
	"path"
	"regexp"
	"strings"
)

var (
	// jarMarker is the jar at the end of a loader's enhanced stack trace line,
	// such as ~[create-1.21.1-6.0.10.jar%23826!/:?].
	jarMarker = regexp.MustCompile(`\[([^\[\]]+?\.jar)[^\[\]]*\]`)
	// mixinHandler is a method that Mixin generated into another class, such
	// as handler$fci000$watut$onLoadShaders.
	mixinHandler = regexp.MustCompile(`[.(]handler\$[0-9A-Za-z]+\$([A-Za-z0-9_.-]+)\$`)
	// mixinFromMod is how Mixin names the mod of a mixin in an error message,
	// as in "foo.mixins.json:BarMixin from mod foo".
	mixinFromMod = regexp.MustCompile(`(?i)\bfrom mod ['"]?([A-Za-z0-9_.-]+)['"]?`)
	// failureModRequires finds the mod that a loader's failure message names.
	failureModRequires = regexp.MustCompile(`(?i)\bmod ['"]?([A-Za-z0-9_.-]+)['"]? (?:requires|is|has|failed|needs)\b`)
	// failureModParens finds a mod id in "Display Name (modid) has failed".
	failureModParens = regexp.MustCompile(`(?i)^[^()]{1,80} \(([a-z0-9_.-]+)\) (?:has failed|failed|requires)\b`)
)

// SuspectedMods returns the mods that a crash report blames, in the order the
// report shows them. It reads the loader's explicit suspects, its mod loading
// failures and the mod classes and mixin handlers on the crash's stack. Each
// entry is "modid", or "modid (jar)" when the jar is known. It never returns
// the report's whole mod list, and there are at most 5 entries.
func SuspectedMods(report string) []string {
	lines := reportLines(report)
	s := &suspects{knownJars: map[string]string{}, knownIDs: map[string]string{}, order: nil}
	s.readModList(lines)
	s.readReported(lines)
	s.readStack(lines)
	return s.entries()
}

// suspect is one mod that a report blames.
type suspect struct {
	id  string // the mod id, lower case, or ""
	jar string // the file name of the mod's jar, or ""
}

// suspects collects the mods of one report, without duplicates.
type suspects struct {
	knownJars map[string]string // lower jar file name -> mod id
	knownIDs  map[string]string // lower mod id -> jar file name
	order     []suspect
}

// reportLines cleans every line of a report without shortening it.
func reportLines(report string) []string {
	raw := strings.Split(report, "\n")
	lines := make([]string, len(raw))
	for i, line := range raw {
		lines[i] = cleanLine(strings.TrimSuffix(line, "\r"))
	}
	return lines
}

// readModList reads the Mod List table of a Forge or NeoForge report. It is
// only a map from mod ids to jar names; mods are not suspects for being in it.
func (s *suspects) readModList(lines []string) {
	inList := false
	for _, line := range lines {
		if _, ok := cutFold(line, "Mod List:"); ok {
			inList = true
			continue
		}
		if !inList {
			continue
		}
		if !strings.Contains(line, "|") {
			inList = false
			continue
		}
		fields := strings.Split(line, "|")
		if len(fields) < 3 {
			continue
		}
		jar, id := modJar(fields[0]), cleanModID(fields[2])
		if jar == "" || id == "" || isNotMod(id) {
			continue
		}
		s.knownJars[strings.ToLower(jar)] = id
		s.knownIDs[id] = jar
	}
}

// loadingSection is a "-- ... --" part of a report that may name mods.
type loadingSection struct {
	id      string
	jar     string
	failure []string
	active  bool
}

// readReported reads the mods that the report itself names: Suspected Mods
// lines and sections, and mod loading issue sections with their Mod file.
func (s *suspects) readReported(lines []string) {
	inSuspects := false
	section := loadingSection{id: "", jar: "", failure: nil, active: false}
	flush := func() {
		if !section.active {
			return
		}
		id, jar := section.id, section.jar
		if id == "" && jar != "" {
			id = s.knownJars[strings.ToLower(jar)]
		}
		if id == "" {
			for _, text := range section.failure {
				if found := failureModID(text); found != "" {
					id = found
					break
				}
			}
		}
		s.add(id, jar)
		section = loadingSection{id: "", jar: "", failure: nil, active: false}
	}
	for _, line := range lines {
		if title, ok := sectionTitle(line); ok {
			flush()
			inSuspects = strings.EqualFold(title, "Suspected Mods") || strings.EqualFold(title, "Suspected Mod")
			section = loadingSection{id: "", jar: "", failure: nil, active: true}
			if rest, ok := cutFold(title, "Mod loading issue for:"); ok {
				section.id = cleanModID(rest)
			} else if rest, ok := strings.CutPrefix(title, "MOD "); ok {
				section.id = cleanModID(rest)
			}
			continue
		}
		if inSuspects {
			if line == "" || strings.EqualFold(line, "Details:") {
				continue
			}
			item := line
			if rest, ok := cutFold(item, "Suspected Mods:"); ok {
				item = rest
			} else if rest, ok := cutFold(item, "Suspected Mod:"); ok {
				item = rest
			}
			s.readSuspectList(item)
		}
		if rest, ok := cutFold(line, "Suspected Mods:"); ok {
			s.readSuspectList(rest)
		} else if rest, ok := cutFold(line, "Suspected Mod:"); ok {
			s.readSuspectList(rest)
		}
		if !section.active || inSuspects {
			continue
		}
		if rest, ok := cutFold(line, "Mod file:"); ok {
			section.jar = modJar(rest)
		} else if rest, ok := cutFold(line, "Failure message:"); ok {
			section.failure = append(section.failure, rest)
		}
	}
	flush()
}

// readSuspectList reads a comma separated Suspected Mods value, such as
// "Oculus (oculus), Version: 1.8.0".
func (s *suspects) readSuspectList(text string) {
	for _, item := range strings.Split(text, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if _, ok := cutFold(item, "Version:"); ok {
			continue
		}
		s.addItem(item)
	}
}

// addItem reads one entry of a Suspected Mods list or section: "modid",
// "jar.jar", or "Display (modid)" / "Display (mod.jar)".
func (s *suspects) addItem(item string) {
	item = strings.TrimSpace(item)
	if item == "" {
		return
	}
	id, jar := "", ""
	if open := strings.LastIndexByte(item, '('); open >= 0 && strings.HasSuffix(item, ")") {
		inner := strings.TrimSpace(item[open+1 : len(item)-1])
		display := strings.TrimSpace(item[:open])
		if foundJar := modJar(inner); foundJar != "" {
			jar = foundJar
			if candidate := cleanModID(display); candidate != "" && !isNotMod(candidate) {
				id = candidate
			}
		} else {
			id = cleanModID(inner)
		}
	} else if foundJar := modJar(item); foundJar != "" {
		jar = foundJar
	} else {
		id = cleanModID(item)
	}
	s.add(id, jar)
}

// failureModID finds the mod named in a loader's Failure message.
func failureModID(text string) string {
	for _, re := range []*regexp.Regexp{failureModRequires, failureModParens} {
		match := re.FindStringSubmatch(text)
		if len(match) < 2 {
			continue
		}
		if id := cleanModID(match[1]); id != "" && !isNotMod(id) {
			return id
		}
	}
	return ""
}

// readStack reads the mods that the crash's stack trace shows: FML's
// TRANSFORMER/<modid>@<version>/ frames, Mixin's generated handler methods,
// the jar marker of a frame, and Mixin errors that name a mod.
func (s *suspects) readStack(lines []string) {
	for _, line := range lines {
		if title, ok := sectionTitle(line); ok {
			lower := strings.ToLower(title)
			if lower == "thread dump" || lower == "system details" {
				break
			}
		}
		if strings.HasPrefix(line, "at ") {
			s.readFrame(line)
			continue
		}
		lower := strings.ToLower(line)
		if !strings.Contains(lower, "mixin") || !strings.Contains(lower, "from mod") {
			continue
		}
		for _, match := range mixinFromMod.FindAllStringSubmatch(line, -1) {
			if len(match) > 1 {
				s.add(cleanModID(match[1]), "")
			}
		}
	}
}

// readFrame reads one stack trace line.
func (s *suspects) readFrame(line string) {
	jar := ""
	if match := jarMarker.FindStringSubmatch(line); len(match) > 1 {
		jar = modJar(match[1])
	}
	id := ""
	if index := strings.Index(line, "TRANSFORMER/"); index >= 0 {
		rest := line[index+len("TRANSFORMER/"):]
		if slash := strings.IndexByte(rest, '/'); slash >= 0 {
			rest = rest[:slash]
		}
		if at := strings.IndexByte(rest, '@'); at > 0 {
			id = cleanModID(rest[:at])
		}
	}
	switch {
	case id != "" && !isNotMod(id):
		s.add(id, jar)
	case id == "" && jar != "" && !bootstrapFrame(line):
		s.add("", jar)
	}
	if match := mixinHandler.FindStringSubmatch(line); len(match) > 1 {
		if handlerID := cleanModID(match[1]); handlerID != "" && !isNotMod(handlerID) {
			s.add(handlerID, "")
		}
	}
}

// add records a suspect, filling its jar or id from the report's Mod List
// when one is missing. It merges duplicates and keeps at most maxSuspects.
func (s *suspects) add(id, jar string) {
	id = cleanModID(id)
	if id != "" && isNotMod(id) {
		id = ""
	}
	if id == "" && jar != "" {
		id = s.knownJars[strings.ToLower(jar)]
	}
	if jar == "" && id != "" {
		jar = s.knownIDs[id]
	}
	if id == "" && jar != "" && !plausibleModJar(jar) {
		jar = ""
	}
	if id == "" && jar == "" {
		return
	}
	for i := range s.order {
		existing := &s.order[i]
		if id != "" && existing.id == id {
			if existing.jar == "" && jar != "" {
				existing.jar = jar
			}
			return
		}
		if jar != "" && strings.EqualFold(existing.jar, jar) && (existing.id == "" || existing.id == id) {
			if existing.id == "" && id != "" {
				existing.id = id
			}
			if existing.jar == "" {
				existing.jar = jar
			}
			return
		}
	}
	if len(s.order) >= maxSuspects {
		return
	}
	s.order = append(s.order, suspect{id: id, jar: jar})
}

// entries formats the suspects as "modid" or "modid (jar)".
func (s *suspects) entries() []string {
	entries := make([]string, 0, len(s.order))
	for _, mod := range s.order {
		switch {
		case mod.id != "" && mod.jar != "":
			entries = append(entries, mod.id+" ("+mod.jar+")")
		case mod.id != "":
			entries = append(entries, mod.id)
		case mod.jar != "":
			entries = append(entries, mod.jar)
		}
	}
	return entries
}

// sectionTitle returns the title of a "-- Title --" section line.
func sectionTitle(line string) (string, bool) {
	if len(line) < 5 || !strings.HasPrefix(line, "-- ") || !strings.HasSuffix(line, " --") {
		return "", false
	}
	return strings.TrimSpace(line[3 : len(line)-3]), true
}

// cleanModID returns a mod id that is safe to print, in lower case, or "".
func cleanModID(s string) string {
	s = CleanText(s)
	if s == "" || len(s) > 64 {
		return ""
	}
	for _, r := range s {
		if !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-.", r) {
			return ""
		}
	}
	return strings.ToLower(s)
}

// isNotMod reports whether an id names the game or a loader instead of a mod.
func isNotMod(id string) bool {
	switch strings.ToLower(id) {
	case "minecraft", "neoforge", "forge", "fml", "fml_loader", "fabric", "fabricloader", "fabric_loader", "fabric-loader",
		"quilt", "quilt_loader", "quiltloader", "quilt-loader", "java", "modlauncher", "bootstraplauncher", "securejarhandler",
		"eventbus", "bus", "sponge", "mixin", "cpw.mods.modlauncher", "cpw.mods.bootstraplauncher",
		"none", "unknown", "vanilla", "n/a":
		return true
	}
	return false
}

// modJar returns the file name of a jar, or "". Paths with either slash work.
func modJar(s string) string {
	s = CleanText(strings.ReplaceAll(s, `\`, "/"))
	s = path.Base(s)
	if s == "." || s == "/" || !strings.EqualFold(path.Ext(s), ".jar") || len(s) > 200 {
		return ""
	}
	return s
}

// bootstrapFrame reports whether a stack frame belongs to a launcher, a loader
// or the Java runtime, so its jar is not a mod.
func bootstrapFrame(line string) bool {
	lower := strings.ToLower(line)
	for _, part := range []string{
		"org.prismlauncher.", "io.github.zekerzhayard.", "com.moulberry.", "cpw.mods.", "net.neoforged.fml.",
		"net.fabricmc.loader.", "org.spongepowered.asm.", "mc-bootstrap/", "java.base/", "jdk.",
	} {
		if strings.Contains(lower, part) {
			return true
		}
	}
	return false
}

// plausibleModJar reports whether a jar name that is not in the Mod List can
// name a mod, rather than the game or a loader.
func plausibleModJar(jar string) bool {
	lower := strings.ToLower(jar)
	for _, prefix := range []string{
		"neoforge-", "forge-", "forgewrapper", "client-", "server-", "fabric-loader", "fabricloader", "quilt-loader", "quiltloader",
		"launchwrapper", "newlaunch", "prism-", "prismlauncher", "loader-", "modlauncher", "bootstraplauncher", "securejarhandler",
		"eventbus-", "bus-", "fml", "sponge-mixin", "mixin-", "slf4j", "log4j", "asm-", "guava-", "lwjgl", "netty-", "jline-",
		"authlib-", "datafixerupper", "brigadier-", "fastutil-", "oshi-", "jna-", "icu4j-", "gson-", "commons-", "javax.", "jopt",
	} {
		if strings.HasPrefix(lower, prefix) {
			return false
		}
	}
	return !strings.Contains(lower, "minecraft")
}
