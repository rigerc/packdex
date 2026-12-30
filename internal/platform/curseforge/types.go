package curseforge

import (
	"cmp"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

const (
	classMods          = 6
	classResourcePacks = 12
	classShaders       = 6552

	statusAbandoned = 8
	algoSHA1        = 1

	relationOptional     = 2
	relationRequired     = 3
	relationIncompatible = 5
)

type envelope[T any] struct {
	Data       T           `json:"data"`
	Pagination *pagination `json:"pagination"`
}

type pagination struct {
	TotalCount int `json:"totalCount"`
}

type mod struct {
	ID      int64  `json:"id"`
	GameID  int    `json:"gameId"`
	ClassID int    `json:"classId"`
	Name    string `json:"name"`
	Slug    string `json:"slug"`
	Summary string `json:"summary"`
	Status  int    `json:"status"`
	Links   struct {
		WebsiteURL string `json:"websiteUrl"`
	} `json:"links"`
	Logo struct {
		ThumbnailURL string `json:"thumbnailUrl"`
	} `json:"logo"`
	DownloadCount        float64 `json:"downloadCount"`
	AllowModDistribution *bool   `json:"allowModDistribution"`
	LatestFiles          []file  `json:"latestFiles"`
}

type file struct {
	ID              int64     `json:"id"`
	GameID          int       `json:"gameId"`
	ModID           int64     `json:"modId"`
	IsAvailable     bool      `json:"isAvailable"`
	DisplayName     string    `json:"displayName"`
	FileName        string    `json:"fileName"`
	ReleaseType     int       `json:"releaseType"`
	FileDate        time.Time `json:"fileDate"`
	FileLength      int64     `json:"fileLength"`
	DownloadURL     string    `json:"downloadUrl"`
	GameVersions    []string  `json:"gameVersions"`
	FileFingerprint int64     `json:"fileFingerprint"`
	Hashes          []struct {
		Value string `json:"value"`
		Algo  int    `json:"algo"`
	} `json:"hashes"`
	Dependencies []struct {
		ModID        int64 `json:"modId"`
		RelationType int   `json:"relationType"`
	} `json:"dependencies"`

	// assumed holds loaders known from the API filter rather than from tags.
	assumed []string
}

type matches struct {
	ExactMatches []struct {
		File file `json:"file"`
	} `json:"exactMatches"`
}

var minecraftVersion = regexp.MustCompile(`^\d+\.\d+(\.\d+)?$`)

// loaderType is the API's ModLoaderType value.
func loaderType(name string) (int, bool) {
	switch strings.ToLower(name) {
	case "forge":
		return 1, true
	case "fabric":
		return 4, true
	case "quilt":
		return 5, true
	case "neoforge":
		return 6, true
	}
	return 0, false
}

func classOf(t model.Type) int {
	switch t {
	case model.TypeResourcePack:
		return classResourcePacks
	case model.TypeShader:
		return classShaders
	default:
		return classMods
	}
}

func (m mod) supported() bool {
	return m.GameID == gameMinecraft &&
		(m.ClassID == classMods || m.ClassID == classResourcePacks || m.ClassID == classShaders)
}

func (m mod) project() platform.Project {
	kind := model.TypeMod
	switch m.ClassID {
	case classResourcePacks:
		kind = model.TypeResourcePack
	case classShaders:
		kind = model.TypeShader
	}
	return platform.Project{
		Source:       model.CurseForge,
		ID:           strconv.FormatInt(m.ID, 10),
		Slug:         m.Slug,
		Name:         m.Name,
		Summary:      m.Summary,
		Type:         kind,
		Side:         side(m.LatestFiles),
		License:      "",
		PageURL:      m.Links.WebsiteURL,
		Downloads:    int64(m.DownloadCount),
		Archived:     m.Status == statusAbandoned,
		Distribution: m.AllowModDistribution,
		IconURL:      m.Logo.ThumbnailURL,
		Categories:   nil,
	}
}

// side reads the environment tags of files; without any it is unknown.
func side(files []file) model.Side {
	var client, server bool
	for _, f := range files {
		client = client || slices.Contains(f.GameVersions, "Client")
		server = server || slices.Contains(f.GameVersions, "Server")
	}
	switch {
	case client && server:
		return model.SideBoth
	case client:
		return model.SideClient
	case server:
		return model.SideServer
	}
	return ""
}

func (f file) loaders() []string {
	var out []string
	for _, tag := range f.GameVersions {
		if _, ok := loaderType(tag); ok {
			out = append(out, strings.ToLower(tag))
		}
	}
	return out
}

// matches checks the tags as well, since the API filter is looser than them.
func (f file) matches(minecraft, loader string) bool {
	if minecraft != "" && !slices.Contains(f.GameVersions, minecraft) {
		return false
	}
	tagged := f.loaders()
	return loader == "" || len(tagged) == 0 || slices.Contains(tagged, loader)
}

func newestFirst(a, b file) int {
	if c := b.FileDate.Compare(a.FileDate); c != 0 {
		return c
	}
	return cmp.Compare(b.ID, a.ID)
}

func (f file) release(distribution *bool) platform.Release {
	name := f.DisplayName
	if name == "" {
		name = f.FileName
	}
	version := name
	if ext := strings.ToLower(path.Ext(name)); ext == ".jar" || ext == ".zip" {
		version = name[:len(name)-len(ext)]
	}

	channel := model.ChannelAlpha
	switch f.ReleaseType {
	case 1:
		channel = model.ChannelRelease
	case 2:
		channel = model.ChannelBeta
	}

	var sha1 string
	for _, h := range f.Hashes {
		if h.Algo == algoSHA1 {
			sha1 = strings.ToLower(h.Value)
		}
	}

	var minecraft []string
	for _, tag := range f.GameVersions {
		if minecraftVersion.MatchString(tag) {
			minecraft = append(minecraft, tag)
		}
	}
	loaders := f.loaders()
	if len(loaders) == 0 {
		loaders = f.assumed
	}

	var deps []platform.Dependency
	for _, d := range f.Dependencies {
		var kind platform.DependencyKind
		switch d.RelationType {
		case relationRequired:
			kind = platform.DependencyRequired
		case relationOptional:
			kind = platform.DependencyOptional
		case relationIncompatible:
			kind = platform.DependencyIncompatible
		default:
			continue
		}
		deps = append(deps, platform.Dependency{Kind: kind, ProjectID: strconv.FormatInt(d.ModID, 10), VersionID: ""})
	}

	return platform.Release{
		File: model.FileRef{
			Source:       model.CurseForge,
			ProjectID:    strconv.FormatInt(f.ModID, 10),
			FileID:       strconv.FormatInt(f.ID, 10),
			Repo:         "",
			Tag:          "",
			Path:         "",
			Filename:     f.FileName,
			Size:         f.FileLength,
			Hashes:       model.Hashes{SHA1: sha1, SHA512: "", Fingerprint: uint32(f.FileFingerprint)}, //nolint:gosec // the API's int64 holds an unsigned 32-bit hash
			URL:          "",
			Distribution: distribution,
		},
		Name:         name,
		Version:      version,
		Channel:      channel,
		Published:    f.FileDate,
		Minecraft:    minecraft,
		Loaders:      loaders,
		Dependencies: deps,
	}
}
