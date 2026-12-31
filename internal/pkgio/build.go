package pkgio

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/rigerc/packdex/internal/fetch"
	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
)

// fetchItems downloads the items for which want is true.
func fetchItems(ctx context.Context, f Fetcher, items []item, want func(item) bool) (map[string]fetch.Result, error) {
	refs := map[string]model.FileRef{}
	for _, it := range items {
		if want(it) {
			refs[it.key] = it.ref
		}
	}
	if len(refs) == 0 {
		return nil, nil
	}
	results, err := f.FetchAll(ctx, refs)
	if err != nil {
		return nil, fmt.Errorf("download files for export: %w", err)
	}
	for key := range refs {
		if _, ok := results[key]; !ok {
			return nil, failf(model.CodeInternal, "", "download of %s returned no file", key)
		}
	}
	return results, nil
}

type mrIndex struct {
	FormatVersion int               `json:"formatVersion"`
	Game          string            `json:"game"`
	VersionID     string            `json:"versionId"`
	Name          string            `json:"name"`
	Summary       string            `json:"summary,omitempty"`
	Files         []mrFile          `json:"files"`
	Dependencies  map[string]string `json:"dependencies"`
}

type mrFile struct {
	Path      string   `json:"path"`
	Hashes    mrHashes `json:"hashes"`
	Env       *mrEnv   `json:"env,omitempty"`
	Downloads []string `json:"downloads"`
	FileSize  int64    `json:"fileSize"`
}

type mrHashes struct {
	SHA1   string `json:"sha1"`
	SHA512 string `json:"sha512"`
}

type mrEnv struct {
	Client string `json:"client"`
	Server string `json:"server"`
}

func envFor(it item) *mrEnv {
	value := func(target model.Side) string {
		switch {
		case !it.side.On(target):
			return "unsupported"
		case it.rule.Optional:
			return "optional"
		default:
			return "required"
		}
	}
	return &mrEnv{Client: value(model.SideClient), Server: value(model.SideServer)}
}

func buildMrpack(ctx context.Context, o ExportOptions, p plan) ([]zipEntry, error) {
	results, err := fetchItems(ctx, o.Fetcher, p.items, func(it item) bool {
		return it.bundle || it.ref.Hashes.SHA1 == "" || it.ref.Hashes.SHA512 == "" || it.ref.Size == 0
	})
	if err != nil {
		return nil, err
	}
	packLoader, err := loader.Get(o.Manifest.Loader.Name)
	if err != nil {
		return nil, err
	}
	index := mrIndex{
		FormatVersion: 1,
		Game:          "minecraft",
		VersionID:     o.Manifest.Version,
		Name:          o.Manifest.Name,
		Summary:       o.Manifest.Summary,
		Files:         []mrFile{},
		Dependencies: map[string]string{
			"minecraft":           o.Manifest.Minecraft,
			packLoader.ExportID(): o.Manifest.Loader.Version,
		},
	}
	var entries []zipEntry
	overrides := map[model.Side]string{model.SideBoth: "overrides", model.SideClient: "client-overrides", model.SideServer: "server-overrides"}
	for _, it := range p.items {
		if it.bundle {
			entries = append(entries, fileEntry(overrides[it.side]+"/"+it.path(), results[it.key].Path))
			continue
		}
		hashes, size := mrHashes{SHA1: it.ref.Hashes.SHA1, SHA512: it.ref.Hashes.SHA512}, it.ref.Size
		if r, ok := results[it.key]; ok {
			hashes, size = mrHashes{SHA1: r.Hashes.SHA1, SHA512: r.Hashes.SHA512}, r.Size
		}
		index.Files = append(index.Files, mrFile{
			Path:      it.path(),
			Hashes:    hashes,
			Env:       envFor(it),
			Downloads: []string{encodeURL(it.ref.URL)},
			FileSize:  size,
		})
	}
	slices.SortFunc(index.Files, func(a, b mrFile) int { return cmp.Compare(a.Path, b.Path) })
	data, err := marshalJSON(index)
	if err != nil {
		return nil, err
	}
	entries = append(entries, dataEntry("modrinth.index.json", data))
	for side, prefix := range map[string]string{"common": "overrides/", "client": "client-overrides/", "server": "server-overrides/"} {
		for _, f := range p.files[side] {
			entries = append(entries, f.entry(prefix))
		}
	}
	return entries, nil
}

// overlay merges files/common with one side folder; the side wins.
func overlay(p plan, side, prefix string) []zipEntry {
	merged := map[string]localFile{}
	for _, name := range []string{"common", side} {
		for _, f := range p.files[name] {
			merged[model.FoldPath(f.rel)] = f
		}
	}
	entries := make([]zipEntry, 0, len(merged))
	for _, f := range merged {
		entries = append(entries, f.entry(prefix))
	}
	return entries
}

type cfManifest struct {
	Minecraft       cfMinecraft `json:"minecraft"`
	ManifestType    string      `json:"manifestType"`
	ManifestVersion int         `json:"manifestVersion"`
	Name            string      `json:"name"`
	Version         string      `json:"version"`
	Author          string      `json:"author"`
	Files           []cfFile    `json:"files"`
	Overrides       string      `json:"overrides"`
}

type cfMinecraft struct {
	Version    string     `json:"version"`
	ModLoaders []cfLoader `json:"modLoaders"`
	// RecommendedRAM is a number of MiB. CurseForge does not document it, so any
	// value must be readable.
	RecommendedRAM json.RawMessage `json:"recommendedRam,omitempty"`
}

type cfLoader struct {
	ID      string `json:"id"`
	Primary bool   `json:"primary"`
}

type cfFile struct {
	ProjectID int64 `json:"projectID"`
	FileID    int64 `json:"fileID"`
	Required  bool  `json:"required"`
}

func buildCurseForge(ctx context.Context, o ExportOptions, p plan) ([]zipEntry, error) {
	results, err := fetchItems(ctx, o.Fetcher, p.items, func(it item) bool { return it.bundle })
	if err != nil {
		return nil, err
	}
	m := cfManifest{
		Minecraft: cfMinecraft{
			Version:        o.Manifest.Minecraft,
			ModLoaders:     []cfLoader{{ID: o.Manifest.Loader.Name + "-" + o.Manifest.Loader.Version, Primary: true}},
			RecommendedRAM: nil,
		},
		ManifestType:    "minecraftModpack",
		ManifestVersion: 1,
		Name:            o.Manifest.Name,
		Version:         o.Manifest.Version,
		Author:          strings.Join(o.Manifest.Authors, ", "),
		Files:           []cfFile{},
		Overrides:       "overrides",
	}
	if o.ClientMemory != 0 {
		m.Minecraft.RecommendedRAM = strconv.AppendInt(nil, int64(o.ClientMemory), 10)
	}
	entries := overlay(p, "client", "overrides/")
	var list bytes.Buffer
	list.WriteString("<ul>\n")
	for _, it := range p.items {
		if link := projectLink(it.entry); link != "" {
			fmt.Fprintf(&list, "<li><a href=\"%s\">%s</a></li>\n", html.EscapeString(link), html.EscapeString(it.entry.Name))
		} else {
			fmt.Fprintf(&list, "<li>%s</li>\n", html.EscapeString(it.entry.Name))
		}
		if it.bundle {
			entries = append(entries, fileEntry("overrides/"+it.path(), results[it.key].Path))
			continue
		}
		project, perr := strconv.ParseInt(it.ref.ProjectID, 10, 64)
		file, ferr := strconv.ParseInt(it.ref.FileID, 10, 64)
		if perr != nil || ferr != nil {
			return nil, failf(model.CodeLockInvalid, "Re-add the entry", "%s has a CurseForge record without numeric IDs", it.key)
		}
		m.Files = append(m.Files, cfFile{ProjectID: project, FileID: file, Required: it.rule.StartsOn()})
	}
	list.WriteString("</ul>\n")
	slices.SortFunc(m.Files, func(a, b cfFile) int {
		return cmp.Or(cmp.Compare(a.ProjectID, b.ProjectID), cmp.Compare(a.FileID, b.FileID))
	})
	data, err := marshalJSON(m)
	if err != nil {
		return nil, err
	}
	return append(entries, dataEntry("manifest.json", data), dataEntry("modlist.html", list.Bytes())), nil
}

// buildServer bundles every server jar, so all of them appear in bundled.md.
func buildServer(ctx context.Context, o ExportOptions, p plan, bundled []Bundled) ([]zipEntry, error) {
	results, err := fetchItems(ctx, o.Fetcher, p.items, func(item) bool { return true })
	if err != nil {
		return nil, err
	}
	entries := overlay(p, "server", "")
	for _, it := range p.items {
		entries = append(entries, fileEntry(it.path(), results[it.key].Path))
	}
	return append(entries, dataEntry("bundled.md", bundledMarkdown(bundled))), nil
}

// buildPackdex stores the pack itself. Its two files go in as they are on disk:
// o.Lock may hold licenses that packdex.lock does not have.
func buildPackdex(ctx context.Context, o ExportOptions, p plan) ([]zipEntry, error) {
	results, err := fetchItems(ctx, o.Fetcher, p.items, func(it item) bool { return it.bundle })
	if err != nil {
		return nil, err
	}
	entries := []zipEntry{
		fileEntry(manifest.Filename, filepath.Join(o.PackDir, manifest.Filename)),
		fileEntry(lock.Filename, filepath.Join(o.PackDir, lock.Filename)),
	}
	stored := map[string]bool{}
	for _, it := range p.items {
		if !it.bundle || stored[it.ref.Path] {
			continue // two entries may use one jar
		}
		stored[it.ref.Path] = true
		entries = append(entries, fileEntry(it.ref.Path, results[it.key].Path))
	}
	for side, files := range p.files {
		for _, f := range files {
			entries = append(entries, f.entry("files/"+side+"/"))
		}
	}
	return entries, checkReadable(entries)
}

func bundledMarkdown(bundled []Bundled) []byte {
	var b bytes.Buffer
	b.WriteString("# Bundled files\n\n")
	if len(bundled) == 0 {
		b.WriteString("No files are bundled.\n")
		return b.Bytes()
	}
	b.WriteString("These files are included in the export and redistributed with it.\n\n")
	b.WriteString("| File | License | Project |\n|---|---|---|\n")
	escape := strings.NewReplacer("\\", "\\\\", "|", "\\|", "[", "\\[", "]", "\\]", "<", "&lt;", "\n", " ", "\r", " ")
	for _, f := range bundled {
		project := escape.Replace(f.Name)
		if f.Link != "" {
			link := strings.NewReplacer("(", "%28", ")", "%29", "|", "%7C").Replace(encodeURL(f.Link))
			project = "[" + project + "](" + link + ")"
		}
		fmt.Fprintf(&b, "| %s | %s | %s |\n", escape.Replace(f.File), escape.Replace(cmp.Or(f.License, "unknown")), project)
	}
	return b.Bytes()
}

// encodeURL percent-encodes what RFC 3986 does not allow in a URL and keeps
// existing escapes, so an encoded URL is unchanged.
func encodeURL(raw string) string {
	const allowed = "-._~:/?#@!$&'()*+,;="
	prefix, rest := "", raw
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		// Brackets are legal in an IPv6 host only, so leave the authority alone.
		if i := strings.Index(raw, "://"); i >= 0 {
			end := strings.IndexAny(raw[i+3:], "/?#")
			if end < 0 {
				return raw
			}
			prefix, rest = raw[:i+3+end], raw[i+3+end:]
		}
	}
	var b strings.Builder
	b.WriteString(prefix)
	for i := 0; i < len(rest); i++ {
		c := rest[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', strings.IndexByte(allowed, c) >= 0:
			b.WriteByte(c)
		case c == '%' && i+2 < len(rest) && isHex(rest[i+1]) && isHex(rest[i+2]):
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func marshalJSON[T any](v T) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, fmt.Errorf("encode JSON: %w", err)
	}
	return b.Bytes(), nil
}
