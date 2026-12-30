package app

import (
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/rigerc/packdex/internal/model"
)

type refKind int

const (
	refPlatform refKind = iota
	refGitHub
	refURL
	refLocal
)

// ref is what a user typed, split into its parts.
type ref struct {
	kind      refKind
	source    model.Source // platform refs only; "" when not named
	value     string       // slug, ID, owner/repo, URL or file path
	typ       model.Type   // "" when the ref does not say
	pin, tag  string
	assetName string // from a release download URL
	// channel is the stability of a recognised jar, when it is not a release.
	channel model.Channel
}

// parseRef accepts the forms of packdex add. dir resolves file paths.
func parseRef(dir, raw string) (ref, error) {
	r := ref{kind: refPlatform, source: "", value: raw, typ: "", pin: "", tag: "", assetName: "", channel: ""}
	lower := strings.ToLower(raw)
	switch {
	case raw == "":
		return r, usage("empty project name", "")
	case strings.HasPrefix(lower, "mr:"):
		r.source, r.value = model.Modrinth, raw[3:]
	case strings.HasPrefix(lower, "cf:"):
		r.source, r.value = model.CurseForge, raw[3:]
	case strings.HasPrefix(lower, "https://"), strings.HasPrefix(lower, "http://"):
		return parseURL(raw)
	case strings.HasSuffix(lower, ".jar"), strings.HasSuffix(lower, ".zip"), strings.ContainsAny(raw, `/\`):
		file := raw
		if !filepath.IsAbs(file) {
			file = filepath.Join(dir, file)
		}
		if info, err := os.Stat(file); err != nil || !info.Mode().IsRegular() {
			return r, &model.Error{Code: model.CodeNotFound, Message: raw + " is not a file", Hint: "Give a slug, an ID, a project URL or the path of a jar", Entries: nil, Err: nil}
		}
		r.kind, r.value = refLocal, file
		return r, nil
	}
	if r.value == "" || strings.ContainsAny(r.value, " /?#") {
		return r, usage(raw+" is not a slug or ID", "Search for it with packdex search")
	}
	return r, nil
}

// parseURL recognises project pages; anything else is a direct download. Its
// errors never repeat the URL, whose query may hold a token.
func parseURL(raw string) (ref, error) {
	r := ref{kind: refURL, source: "", value: raw, typ: "", pin: "", tag: "", assetName: "", channel: ""}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return r, usage("only https URLs can be added", "")
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	part := func(i int) string {
		if i < len(parts) {
			return parts[i]
		}
		return ""
	}
	bad := usage("this "+u.Host+" address does not name a project", "Copy the address of the project page or of one version")
	switch strings.TrimPrefix(strings.ToLower(u.Host), "www.") {
	case "modrinth.com":
		if part(1) == "" {
			return r, bad
		}
		r.kind, r.source, r.value = refPlatform, model.Modrinth, part(1)
		switch part(0) {
		case "mod":
			r.typ = model.TypeMod
		case "resourcepack":
			r.typ = model.TypeResourcePack
		case "shader":
			r.typ = model.TypeShader
		}
		if part(2) == "version" {
			r.pin = part(3)
		}
	case "cdn.modrinth.com":
		if part(0) == "data" && part(2) == "versions" && part(3) != "" {
			r.kind, r.source, r.value, r.pin = refPlatform, model.Modrinth, part(1), part(3)
		}
	case "curseforge.com", "legacy.curseforge.com":
		if part(0) != "minecraft" || part(2) == "" {
			return r, bad
		}
		r.kind, r.source, r.value = refPlatform, model.CurseForge, part(2)
		switch part(1) {
		case "mc-mods":
			r.typ = model.TypeMod
		case "texture-packs":
			r.typ = model.TypeResourcePack
		case "shaders":
			r.typ = model.TypeShader
		default:
			return r, bad
		}
		if part(3) == "files" || part(3) == "download" {
			r.pin = part(4)
		}
	case "github.com":
		if part(1) == "" {
			return r, bad
		}
		r.kind, r.value = refGitHub, part(0)+"/"+strings.TrimSuffix(part(1), ".git")
		if part(2) == "releases" && part(3) == "tag" {
			r.tag = path.Join(parts[4:]...)
		}
		if part(2) == "releases" && part(3) == "download" {
			r.tag, r.assetName = part(4), part(5)
		}
	}
	return r, nil
}
