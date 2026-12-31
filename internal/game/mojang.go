package game

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/rigerc/packdex/internal/java"
	"github.com/rigerc/packdex/internal/model"
)

const (
	prepareDataLimit = 16 << 20
	assetsBaseURL    = "https://resources.download.minecraft.net/"
)

// mojangHosts are where Mojang's files may come from.
func mojangHosts() []string {
	return []string{
		"piston-meta.mojang.com", "piston-data.mojang.com", "libraries.minecraft.net", "resources.download.minecraft.net",
	}
}

// versionJSON is the part of Mojang's version JSON, and of a loader's profile,
// that packdex reads. Unknown fields are ignored.
type versionJSON struct {
	InheritsFrom string `json:"inheritsFrom"`
	Type         string `json:"type"`
	MainClass    string `json:"mainClass"`
	JavaVersion  struct {
		MajorVersion int `json:"majorVersion"`
	} `json:"javaVersion"`
	AssetIndex struct {
		ID string `json:"id"`
		remoteFile
	} `json:"assetIndex"`
	Downloads struct {
		Client remoteFile `json:"client"`
	} `json:"downloads"`
	Libraries []libraryJSON `json:"libraries"`
	Arguments struct {
		// New versions also have "default-user-jvm", memory settings and flags
		// for players of Mojang's launcher. It is ignored: packdex passes its own.
		Game []json.RawMessage `json:"game"`
		JVM  []json.RawMessage `json:"jvm"`
	} `json:"arguments"`
}

type remoteFile struct {
	Path string `json:"path"`
	URL  string `json:"url"`
	SHA1 string `json:"sha1"`
	Size int64  `json:"size"`
}

type libraryJSON struct {
	Name      string `json:"name"`
	Downloads struct {
		Artifact *remoteFile `json:"artifact"`
	} `json:"downloads"`
	Rules []ruleJSON `json:"rules"`
}

type ruleJSON struct {
	Action string `json:"action"`
	OS     struct {
		Name         string          `json:"name"`
		Arch         string          `json:"arch"`
		Version      string          `json:"version"`
		VersionRange json.RawMessage `json:"versionRange"`
	} `json:"os"`
	Features map[string]bool `json:"features"`
}

// minecraftData is what packdex takes from Mojang's version JSON.
type minecraftData struct {
	JavaMajor  int
	Type       string
	MainClass  string
	AssetIndex string
	Index      prepareDownload
	Client     prepareDownload
	Libraries  []library
	JVM, Game  []Argument
}

// library is a library that applies to the system.
type library struct {
	key  string // group:artifact:classifier
	file remoteFile
}

func parseRules(rules []ruleJSON) ([]Rule, error) {
	var out []Rule
	for _, r := range rules {
		if r.Action != "allow" && r.Action != "disallow" {
			return nil, &model.Error{
				Code: model.CodePlatform, Message: "Minecraft's data has a rule that packdex does not know: " + r.Action,
				Hint: "Update packdex", Entries: nil, Err: nil,
			}
		}
		out = append(out, Rule{
			Allow: r.Action == "allow", OS: r.OS.Name, Arch: r.OS.Arch,
			Versioned: r.OS.Version != "" || len(r.OS.VersionRange) > 0, Features: r.Features,
		})
	}
	return out, nil
}

// parseArguments reads arguments, each a string or an object with rules and a
// value that is a string or a list.
func parseArguments(raw []json.RawMessage) ([]Argument, error) {
	bad := func(err error) error {
		return prepareDataError(err, "Minecraft's data has an argument that is not valid")
	}
	out := make([]Argument, 0, len(raw))
	for _, item := range raw {
		var text string
		if json.Unmarshal(item, &text) == nil {
			out = append(out, Argument{Values: []string{text}, Rules: nil})
			continue
		}
		var object struct {
			Rules []ruleJSON      `json:"rules"`
			Value json.RawMessage `json:"value"`
		}
		if err := json.Unmarshal(item, &object); err != nil {
			return nil, bad(err)
		}
		var values []string
		if json.Unmarshal(object.Value, &text) == nil {
			values = []string{text}
		} else if err := json.Unmarshal(object.Value, &values); err != nil {
			return nil, bad(err)
		}
		rules, err := parseRules(object.Rules)
		if err != nil {
			return nil, err
		}
		out = append(out, Argument{Values: values, Rules: rules})
	}
	return out, nil
}

// mavenName splits "group:artifact:version[:classifier][@extension]" into the key
// that tells libraries apart and the path below the libraries folder.
func mavenName(name string) (key, file string, err error) {
	coordinates, extension, found := strings.Cut(name, "@")
	if !found {
		extension = "jar"
	}
	parts := strings.Split(coordinates, ":")
	if len(parts) < 3 || len(parts) > 4 || slices.Contains(parts, "") || extension == "" {
		return "", "", prepareDataError(nil, "Minecraft's data names a library that packdex cannot read: "+name)
	}
	group, artifact, version := parts[0], parts[1], parts[2]
	classifier, suffix := "", ""
	if len(parts) == 4 {
		classifier, suffix = parts[3], "-"+parts[3]
	}
	file = strings.ReplaceAll(group, ".", "/") + "/" + artifact + "/" + version + "/" +
		artifact + "-" + version + suffix + "." + extension
	return group + ":" + artifact + ":" + classifier, file, nil
}

// libraries returns those that apply to the system, with their files below the
// libraries folder.
func libraries(list []libraryJSON, on System) ([]library, error) {
	var out []library
	for _, l := range list {
		rules, err := parseRules(l.Rules)
		if err != nil {
			return nil, err
		}
		ok, err := Allowed(rules, on, nil)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		key, file, err := mavenName(l.Name)
		if err != nil {
			return nil, err
		}
		artifact := remoteFile{Path: file, URL: "", SHA1: "", Size: 0}
		if l.Downloads.Artifact != nil {
			artifact = *l.Downloads.Artifact
			if artifact.Path == "" {
				artifact.Path = file
			}
		}
		artifact.Path = "libraries/" + artifact.Path
		if err := model.CheckRelPath(artifact.Path); err != nil {
			return nil, err
		}
		artifact.SHA1 = strings.ToLower(artifact.SHA1)
		out = append(out, library{key: key, file: artifact})
	}
	return out, nil
}

// mojangFile checks what Mojang says about a file that packdex downloads.
func mojangFile(rel string, f remoteFile) (prepareDownload, error) {
	var none prepareDownload
	if err := model.CheckRelPath(rel); err != nil {
		return none, err
	}
	u, err := url.Parse(f.URL)
	if err != nil || u.Scheme != "https" || u.User != nil || !slices.Contains(mojangHosts(), u.Host) {
		return none, prepareDataError(err, "Mojang's data points outside Mojang's servers for "+rel)
	}
	sum := strings.ToLower(f.SHA1)
	if !isSHA1(sum) || f.Size < 0 {
		return none, prepareDataError(nil, "Mojang's data has no size and SHA-1 for "+rel)
	}
	return prepareDownload{path: rel, url: f.URL, sha1: sum, size: f.Size}, nil
}

func isSHA1(sum string) bool {
	decoded, err := hex.DecodeString(sum)
	return err == nil && len(decoded) == 20
}

// mojangData reads Mojang's data for the version and keeps it for the loader's
// installer. A prepared version does not need the file, so no mark lists it:
// Mojang publishes some of them again.
func (p *preparation) mojangData(ctx context.Context) (minecraftData, error) {
	var none minecraftData
	id := p.q.Minecraft
	body, err := java.VersionData(ctx, p.q.Source, id)
	if err != nil {
		return none, err
	}
	data, err := parseMinecraft(id, body, p.q.System)
	if err != nil {
		return none, err
	}
	if err := p.writeFile(p.versionPath(id, ".json"), body); err != nil {
		return none, err
	}
	return data, nil
}

func parseMinecraft(id string, body []byte, on System) (minecraftData, error) {
	var none minecraftData
	invalid := func(err error) error {
		return prepareDataError(err, "Mojang's data for Minecraft "+id+" is not valid")
	}
	var v versionJSON
	if err := json.Unmarshal(body, &v); err != nil {
		return none, invalid(err)
	}
	major := v.JavaVersion.MajorVersion
	if v.MainClass == "" || major < 8 || major > 999 || model.CheckFilename(v.AssetIndex.ID) != nil {
		return none, invalid(nil)
	}
	sum := strings.ToLower(v.AssetIndex.SHA1)
	if !isSHA1(sum) {
		return none, prepareDataError(nil, "Mojang's data has no SHA-1 for the asset index of Minecraft "+id)
	}
	// Mojang changes an index under the same ID. The game reads whichever name it
	// is given, so with the hash in it other prepared versions keep theirs.
	index := v.AssetIndex.ID + "-" + sum[:12]
	data := minecraftData{
		JavaMajor: major, Type: v.Type, MainClass: v.MainClass, AssetIndex: index,
		Index: prepareDownload{path: "", url: "", sha1: "", size: 0}, Client: prepareDownload{path: "", url: "", sha1: "", size: 0},
		Libraries: nil, JVM: nil, Game: nil,
	}
	var err error
	if data.Index, err = mojangFile(path.Join("assets", "indexes", index+".json"), v.AssetIndex.remoteFile); err != nil {
		return none, err
	}
	if data.Client, err = mojangFile(path.Join("versions", id, id+".jar"), v.Downloads.Client); err != nil {
		return none, err
	}
	if data.Libraries, err = libraries(v.Libraries, on); err != nil {
		return none, err
	}
	if data.JVM, err = parseArguments(v.Arguments.JVM); err != nil {
		return none, err
	}
	if data.Game, err = parseArguments(v.Arguments.Game); err != nil {
		return none, err
	}
	return data, nil
}

// minecraftFiles gets the client, its libraries, the asset index and the assets.
func (p *preparation) minecraftFiles(ctx context.Context, data minecraftData) ([]preparedFile, error) {
	items := []prepareDownload{data.Client, data.Index}
	for _, l := range data.Libraries {
		item, err := mojangFile(l.file.Path, l.file)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	files, err := p.download(ctx, PrepareLibraries, items)
	if err != nil {
		return nil, err
	}
	objects, err := p.assetObjects(data.Index.path)
	if err != nil {
		return nil, err
	}
	assets, err := p.download(ctx, PrepareAssets, objects)
	if err != nil {
		return nil, err
	}
	return append(files, assets...), nil
}

// assetObjects lists the files that an asset index names. Many names share one
// file.
func (p *preparation) assetObjects(rel string) ([]prepareDownload, error) {
	body, err := p.readFile(rel)
	if err != nil {
		return nil, err
	}
	var index struct {
		Objects map[string]struct {
			Hash string `json:"hash"`
			Size int64  `json:"size"`
		} `json:"objects"`
	}
	if err := json.Unmarshal(body, &index); err != nil {
		return nil, prepareDataError(err, "Mojang's asset index is not valid")
	}
	var out []prepareDownload
	for _, object := range index.Objects {
		if !isSHA1(object.Hash) || object.Hash != strings.ToLower(object.Hash) || object.Size < 0 {
			return nil, prepareDataError(nil, "Mojang's asset index has an object that is not valid")
		}
		name := object.Hash[:2] + "/" + object.Hash
		out = append(out, prepareDownload{
			path: "assets/objects/" + name, url: assetsBaseURL + name, sha1: object.Hash, size: object.Size,
		})
	}
	return out, nil
}
