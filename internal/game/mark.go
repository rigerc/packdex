package game

import (
	"encoding/json"
	"path/filepath"
	"strings"
)

const markFormat = 1

// readyMark notes a prepared version: everything to build the Version without
// the network, and the size of every file. Paths are relative to the game folder,
// which may so move.
type readyMark struct {
	Format        int        `json:"format"`
	Minecraft     string     `json:"minecraft"`
	Loader        string     `json:"loader"`
	LoaderVersion string     `json:"loaderVersion"`
	System        System     `json:"system"`
	Type          string     `json:"type"`
	MainClass     string     `json:"mainClass"`
	JavaMajor     int        `json:"javaMajor"`
	AssetIndex    string     `json:"assetIndex"`
	JVM           []Argument `json:"jvm"`
	Game          []Argument `json:"game"`
	Classpath     []string   `json:"classpath"`
	Files         []markFile `json:"files"`
}

type markFile struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

func (p *preparation) markPath() string { return "ready/" + p.spec.ProfileID + ".json" }

// merge puts the loader's profile on top of Mojang's data: the loader's
// libraries first, then Mojang's without those the loader brings in another
// version, and the client jar last. Arguments of Mojang come first.
func (p *preparation) merge(mojang minecraftData, profile loaderProfile, clientJar string) Version {
	var classpath []string
	paths, keys := map[string]bool{}, map[string]bool{}
	add := func(l library) {
		if !paths[l.file.Path] {
			paths[l.file.Path] = true
			classpath = append(classpath, l.file.Path)
		}
	}
	for _, l := range profile.Libraries {
		keys[l.key] = true
		add(l)
	}
	for _, l := range mojang.Libraries {
		if !keys[l.key] {
			add(l)
		}
	}
	return Version{
		ID: p.spec.ProfileID, Minecraft: p.q.Minecraft, Type: mojang.Type, MainClass: profile.MainClass,
		JavaMajor: mojang.JavaMajor, AssetIndex: mojang.AssetIndex,
		JVM: append(mojang.JVM, profile.JVM...), Game: append(mojang.Game, profile.Game...),
		Classpath: append(classpath, clientJar),
		Libraries: "", Assets: "", // readMark sets them, and makes the classpath absolute
	}
}

// writeMark notes a version whose classpath is relative to the game folder.
func (p *preparation) writeMark(v Version, files []preparedFile) error {
	mark := readyMark{
		Format: markFormat, Minecraft: p.q.Minecraft, Loader: p.q.Loader, LoaderVersion: p.q.LoaderVersion,
		System: p.q.System, Type: v.Type, MainClass: v.MainClass, JavaMajor: v.JavaMajor, AssetIndex: v.AssetIndex,
		JVM: v.JVM, Game: v.Game, Classpath: v.Classpath, Files: make([]markFile, 0, len(files)),
	}
	seen := map[string]bool{}
	for _, f := range files {
		if !seen[f.path] {
			seen[f.path] = true
			mark.Files = append(mark.Files, markFile{Path: f.path, Size: f.size})
		}
	}
	body, err := json.Marshal(mark)
	if err != nil {
		return prepareIOError(err, "cannot record the prepared game")
	}
	return p.writeFile(p.markPath(), body)
}

// readMark returns the version of a mark whose files are all there with their
// sizes. Nothing is hashed.
func (p *preparation) readMark() (Version, bool) {
	var none Version
	body, err := p.readFile(p.markPath())
	if err != nil {
		return none, false
	}
	var mark readyMark
	if json.Unmarshal(body, &mark) != nil || mark.Format != markFormat || mark.Minecraft != p.q.Minecraft ||
		mark.Loader != p.q.Loader || mark.LoaderVersion != p.q.LoaderVersion || mark.System != p.q.System ||
		mark.MainClass == "" || len(mark.Files) == 0 || len(mark.Classpath) == 0 {
		return none, false
	}
	there := make(map[string]bool, len(mark.Files))
	for _, f := range mark.Files {
		// Marks of an older packdex list Mojang's data, which starting never reads.
		if f.Path == p.versionPath(mark.Minecraft, ".json") {
			continue
		}
		target, err := p.join(f.Path)
		if err != nil || !hasSize(target, f.Size) {
			return none, false
		}
		there[f.Path] = true
	}
	root := filepath.Clean(p.q.Dir)
	version := Version{
		ID: p.spec.ProfileID, Minecraft: mark.Minecraft, Type: mark.Type, MainClass: mark.MainClass,
		JavaMajor: mark.JavaMajor, AssetIndex: mark.AssetIndex, JVM: mark.JVM, Game: mark.Game,
		Classpath: make([]string, 0, len(mark.Classpath)),
		Libraries: filepath.Join(root, "libraries"), Assets: filepath.Join(root, "assets"),
	}
	for _, rel := range mark.Classpath {
		if !there[rel] || strings.HasPrefix(rel, "/") {
			return none, false
		}
		version.Classpath = append(version.Classpath, filepath.Join(root, filepath.FromSlash(rel)))
	}
	return version, true
}
