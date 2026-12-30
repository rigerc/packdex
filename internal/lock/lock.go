package lock

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"unicode/utf8"

	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
)

func invalid(message string, entries ...string) *model.Error {
	return &model.Error{
		Code: model.CodeLockInvalid, Message: Filename + ": " + message,
		Hint: "Restore " + Filename + " from version control, or delete it and resolve again", Entries: entries, Err: nil,
	}
}

// Parse strictly decodes a lock and checks its shape.
func Parse(data []byte) (*Lock, error) {
	if !utf8.Valid(data) {
		return nil, invalid("not valid UTF-8")
	}
	var head struct {
		LockVersion float64 `json:"lock_version"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return nil, invalid("not valid JSON: " + err.Error())
	}
	if head.LockVersion > Version {
		return nil, &model.Error{
			Code: model.CodeFormatTooNew, Message: fmt.Sprintf("%s has lock_version %g; this packdex reads %d", Filename, head.LockVersion, Version),
			Hint: "Upgrade packdex", Entries: nil, Err: nil,
		}
	}
	if err := checkKeys(data); err != nil {
		return nil, invalid(err.Error())
	}
	data, err := upgrade(data, head.LockVersion)
	if err != nil {
		return nil, invalid(err.Error())
	}
	var raw lockJSON
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil {
		return nil, invalid(err.Error())
	}
	if raw.Loader == nil || raw.Entries == nil {
		return nil, invalid("loader and entries are required")
	}
	l := &Lock{
		Minecraft: raw.Minecraft,
		Loader:    model.Loader{Name: raw.Loader.Name, Version: raw.Loader.Version},
		Entries:   make(map[string]Entry, len(raw.Entries)),
	}
	if err := checkPack(l); err != nil {
		return nil, err
	}
	for _, key := range slices.Sorted(maps.Keys(raw.Entries)) {
		e, err := decodeEntry(key, raw.Entries[key])
		if err != nil {
			return nil, err
		}
		if err := checkEntry(key, e); err != nil {
			return nil, err
		}
		l.Entries[key] = e
	}
	return l, nil
}

// decodeEntry converts the JSON form, rejecting optional values that are
// present but empty, which the in-memory form cannot tell from absent.
func decodeEntry(key string, raw entryJSON) (Entry, error) {
	e := Entry{
		Type: model.Type(raw.Type), Name: raw.Name, Version: raw.Version,
		Minecraft: "", Side: model.Side(raw.Side), Source: model.Source(raw.Source), Request: nil,
		Dependencies: raw.Dependencies, ModDexID: 0, Mods: raw.Mods, NestedMods: raw.NestedMods, License: "",
		Pairing: model.Pairing(raw.Pairing), Requirements: nil, Files: map[model.Source]model.FileRef{},
	}
	if raw.Dependencies == nil {
		return e, invalid(key+": dependencies is required", key)
	}
	if raw.Requirements != nil {
		e.Requirements = make(map[string][]model.Requirement, len(raw.Requirements))
	}
	for id, list := range raw.Requirements {
		e.Requirements[id] = make([]model.Requirement, len(list))
		for i, r := range list {
			if r.Range != nil && *r.Range == "" || r.Side != nil && *r.Side != string(model.SideClient) && *r.Side != string(model.SideServer) {
				return e, invalid(key+": requirements of "+id+" need a non-empty range, and a side of client or server", key)
			}
			need := model.Requirement{Range: "", Side: model.SideBoth}
			if r.Range != nil {
				need.Range = *r.Range
			}
			if r.Side != nil {
				need.Side = model.Side(*r.Side)
			}
			e.Requirements[id][i] = need
		}
	}
	if raw.Minecraft != nil {
		if e.Minecraft = *raw.Minecraft; e.Minecraft == "" {
			return e, invalid(key+": minecraft cannot be empty", key)
		}
	}
	if raw.License != nil {
		if e.License = *raw.License; e.License == "" {
			return e, invalid(key+": license cannot be empty", key)
		}
	}
	if raw.ModDexID != nil {
		if e.ModDexID = *raw.ModDexID; e.ModDexID < 1 {
			return e, invalid(key+": moddex_id must be at least 1", key)
		}
	}
	if r := raw.Request; r != nil {
		req := &manifest.Request{
			Source: "", Modrinth: "", CurseForge: "", Repo: "", Tag: "", Asset: "",
			URL: "", SHA512: "", Path: "", Pin: "", Channel: "", IgnoreDependencies: r.IgnoreDependencies,
		}
		var source, channel, curseforge string
		if r.CurseForge != nil {
			curseforge = string(*r.CurseForge)
		}
		for _, f := range []struct {
			name    string
			present bool
			in      *string
			out     *string
		}{
			{"source", r.Source != nil, r.Source, &source},
			{"modrinth", r.Modrinth != nil, r.Modrinth, &req.Modrinth},
			{"curseforge", r.CurseForge != nil, &curseforge, &req.CurseForge},
			{"repo", r.Repo != nil, r.Repo, &req.Repo},
			{"tag", r.Tag != nil, r.Tag, &req.Tag},
			{"asset", r.Asset != nil, r.Asset, &req.Asset},
			{"url", r.URL != nil, r.URL, &req.URL},
			{"sha512", r.SHA512 != nil, r.SHA512, &req.SHA512},
			{"path", r.Path != nil, r.Path, &req.Path},
			{"pin", r.Pin != nil, r.Pin, &req.Pin},
			{"channel", r.Channel != nil, r.Channel, &channel},
		} {
			if !f.present {
				continue
			}
			if err := manifest.CheckField(f.name, *f.in); err != nil {
				return e, fieldError(key, "request", err)
			}
			*f.out = *f.in
		}
		req.Source, req.Channel = model.Source(source), model.Channel(channel)
		e.Request = req
	}
	return e, decodeFiles(key, raw.Files, e.Files)
}

func decodeFiles(key string, raw filesJSON, out map[model.Source]model.FileRef) error {
	ref := func(source model.Source, filename string, size int64) model.FileRef {
		return model.FileRef{
			Source: source, ProjectID: "", FileID: "", Repo: "", Tag: "", Path: "",
			Filename: filename, Size: size, Hashes: model.Hashes{SHA1: "", SHA512: "", Fingerprint: 0},
			URL: "", Distribution: nil,
		}
	}
	if r := raw.Modrinth; r != nil {
		f := ref(model.Modrinth, r.Filename, r.Size)
		f.ProjectID, f.FileID, f.URL = r.ProjectID, r.VersionID, r.URL
		f.Hashes.SHA1, f.Hashes.SHA512 = r.SHA1, r.SHA512
		out[model.Modrinth] = f
	}
	if r := raw.CurseForge; r != nil {
		f := ref(model.CurseForge, r.Filename, r.Size)
		f.ProjectID, f.FileID = strconv.FormatInt(r.ProjectID, 10), strconv.FormatInt(r.FileID, 10)
		f.Hashes.Fingerprint, f.Distribution = r.Fingerprint, r.Distribution
		for _, h := range []struct{ in, out *string }{{r.SHA1, &f.Hashes.SHA1}, {r.SHA512, &f.Hashes.SHA512}} {
			if h.in == nil {
				continue
			}
			if *h.in == "" {
				return invalid(key+": files.curseforge has an empty hash", key)
			}
			*h.out = *h.in
		}
		out[model.CurseForge] = f
	}
	if r := raw.GitHub; r != nil {
		f := ref(model.GitHub, r.Filename, r.Size)
		f.Repo, f.Tag, f.URL, f.Hashes.SHA512 = r.Repo, r.Tag, r.URL, r.SHA512
		out[model.GitHub] = f
	}
	if r := raw.URL; r != nil {
		f := ref(model.URL, r.Filename, r.Size)
		f.URL, f.Hashes.SHA512 = r.URL, r.SHA512
		out[model.URL] = f
	}
	if r := raw.Local; r != nil {
		f := ref(model.Local, r.Filename, r.Size)
		f.Path, f.Hashes.SHA512 = r.Path, r.SHA512
		out[model.Local] = f
	}
	return nil
}

// Encode writes the canonical form (SPEC section 3.1).
func Encode(l *Lock) ([]byte, error) {
	out := lockJSON{
		Entries:     make(map[string]entryJSON, len(l.Entries)),
		Loader:      &loaderJSON{Name: l.Loader.Name, Version: l.Loader.Version},
		LockVersion: Version,
		Minecraft:   l.Minecraft,
	}
	for _, key := range slices.Sorted(maps.Keys(l.Entries)) {
		e, err := encodeEntry(key, l.Entries[key])
		if err != nil {
			return nil, err
		}
		out.Entries[key] = e
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		return nil, &model.Error{Code: model.CodeInternal, Message: "cannot encode " + Filename, Hint: "", Entries: nil, Err: err}
	}
	return b.Bytes(), nil
}

// sortedSet copies values in the canonical order. It is never nil.
func sortedSet(values []string) []string {
	out := append([]string{}, values...)
	slices.Sort(out)
	return slices.Compact(out)
}

func optional[T ~string](v T) *string {
	if v == "" {
		return nil
	}
	s := string(v)
	return &s
}

func encodeEntry(key string, e Entry) (entryJSON, error) {
	out := entryJSON{
		Dependencies: sortedSet(e.Dependencies), Files: filesJSON{CurseForge: nil, GitHub: nil, Local: nil, Modrinth: nil, URL: nil},
		License: optional(e.License), Minecraft: optional(e.Minecraft), Mods: e.Mods, NestedMods: e.NestedMods, ModDexID: nil,
		Name: e.Name, Pairing: string(e.Pairing), Request: nil,
		Requirements: nil,
		Side:         string(e.Side), Source: string(e.Source), Type: string(e.Type), Version: e.Version,
	}
	if len(e.Requirements) > 0 {
		out.Requirements = make(map[string][]requirementJSON, len(e.Requirements))
	}
	for id, list := range e.Requirements {
		for _, r := range list {
			side := r.Side
			if side == model.SideBoth {
				side = ""
			}
			out.Requirements[id] = append(out.Requirements[id], requirementJSON{Range: optional(r.Range), Side: optional(side)})
		}
	}
	if e.ModDexID != 0 {
		out.ModDexID = &e.ModDexID
	}
	if r := e.Request; r != nil {
		out.Request = &requestJSON{
			Asset: optional(r.Asset), Channel: optional(r.Channel), CurseForge: (*projectRef)(optional(r.CurseForge)),
			IgnoreDependencies: sortedSet(r.IgnoreDependencies), Modrinth: optional(r.Modrinth),
			Path: optional(r.Path), Pin: optional(r.Pin), Repo: optional(r.Repo), SHA512: optional(r.SHA512),
			Source: optional(r.Source), Tag: optional(r.Tag), URL: optional(r.URL),
		}
	}
	for source, f := range e.Files {
		switch source {
		case model.Modrinth:
			out.Files.Modrinth = &modrinthJSON{
				Filename: f.Filename, ProjectID: f.ProjectID, SHA1: f.Hashes.SHA1, SHA512: f.Hashes.SHA512,
				Size: f.Size, URL: f.URL, VersionID: f.FileID,
			}
		case model.CurseForge:
			project, perr := strconv.ParseInt(f.ProjectID, 10, 64)
			file, ferr := strconv.ParseInt(f.FileID, 10, 64)
			if perr != nil || ferr != nil {
				return out, invalid(key+": CurseForge project and file IDs must be integers", key)
			}
			out.Files.CurseForge = &curseForgeJSON{
				Distribution: f.Distribution, FileID: file, Filename: f.Filename, Fingerprint: f.Hashes.Fingerprint,
				ProjectID: project, SHA1: optional(f.Hashes.SHA1), SHA512: optional(f.Hashes.SHA512), Size: f.Size,
			}
		case model.GitHub:
			out.Files.GitHub = &githubJSON{Filename: f.Filename, Repo: f.Repo, SHA512: f.Hashes.SHA512, Size: f.Size, Tag: f.Tag, URL: f.URL}
		case model.URL:
			out.Files.URL = &urlJSON{Filename: f.Filename, SHA512: f.Hashes.SHA512, Size: f.Size, URL: f.URL}
		case model.Local:
			out.Files.Local = &localJSON{Filename: f.Filename, Path: f.Path, SHA512: f.Hashes.SHA512, Size: f.Size}
		default:
			return out, invalid(fmt.Sprintf("%s: unknown source %q", key, source), key)
		}
	}
	return out, nil
}
