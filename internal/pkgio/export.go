// Package pkgio imports and exports modpacks (SPEC section 6).
package pkgio

import (
	"context"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rigerc/packdex/internal/fetch"
	"github.com/rigerc/packdex/internal/gameopts"
	"github.com/rigerc/packdex/internal/license"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
)

// Warning codes reported by import and export.
const (
	WarnBundled         model.Code = "bundle_unverified"
	WarnPairing         model.Code = "unproven_pairing"
	WarnOptionalBundled model.Code = "optional_bundled"
	WarnLoaderID        model.Code = "loader_id_unverified"
	WarnImport          model.Code = "import_adjusted"
	WarnOptions         model.Code = "options_replaced"
)

// Fetcher downloads verified files; *fetch.Fetcher satisfies it.
type Fetcher interface {
	FetchAll(ctx context.Context, files map[string]model.FileRef) (map[string]fetch.Result, error)
}

// Target is an export format.
type Target string

// Export targets.
const (
	TargetModrinth   Target = "modrinth"
	TargetCurseForge Target = "curseforge"
	TargetServer     Target = "server"
	TargetPackdex    Target = "packdex"
)

// Targets lists all export targets.
func Targets() []Target {
	return []Target{TargetModrinth, TargetCurseForge, TargetServer, TargetPackdex}
}

// ExportOptions describes one export.
type ExportOptions struct {
	Manifest *manifest.Manifest
	Lock     *lock.Lock
	PackDir  string
	Fetcher  Fetcher
	Target   Target
	OutDir   string // default <PackDir>/dist
	Strict   bool   // license and pairing warnings stop the export
	Check    bool   // report only: nothing is fetched or written
	// ClientMemory is the heap in MiB that a CurseForge zip recommends; 0 is none.
	ClientMemory int
}

// Bundled is a file that is redistributed inside an export.
type Bundled struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	File    string `json:"file"`
	License string `json:"license,omitempty"`
	Link    string `json:"link,omitempty"`
}

// Blocked is an entry that may not be bundled.
type Blocked struct {
	Key    string `json:"key"`
	Reason string `json:"reason"`
}

// Report says what an export did, or would do with Check.
type Report struct {
	Target   Target          `json:"target"`
	Output   string          `json:"output,omitempty"`
	Bundled  []Bundled       `json:"bundled"`
	Blocked  []Blocked       `json:"blocked,omitempty"`
	Warnings []model.Warning `json:"warnings,omitempty"`
	// Of a packdex archive: the entries that its user can only install with a
	// CurseForge API key, and those to download by hand.
	NeedsKey []string `json:"needs_key,omitempty"`
	Manual   []string `json:"manual,omitempty"`
}

// item is one entry that takes part in an export.
type item struct {
	key    string
	entry  lock.Entry
	rule   manifest.Entry
	side   model.Side
	ref    model.FileRef // referenced record, or the bundled file
	bundle bool
}

func (it item) path() string { return it.entry.Type.Folder() + "/" + it.ref.Filename }

// localFile is a file under files/.
type localFile struct {
	rel  string // slash path in the game folder
	abs  string
	data []byte // the content when it is not that of abs
	exec bool   // the file under files/ is executable
}

func (f localFile) entry(prefix string) zipEntry {
	if f.data != nil {
		return dataEntry(prefix+f.rel, f.data)
	}
	e := fileEntry(prefix+f.rel, f.abs)
	e.exec = f.exec
	return e
}

type plan struct {
	items []item
	files map[string][]localFile // by files/ subfolder
}

// Export builds one export. The report is filled even when the error says that
// entries are blocked or that Strict stopped the run.
func Export(ctx context.Context, o ExportOptions) (Report, error) {
	report := Report{Target: o.Target, Output: "", Bundled: []Bundled{}, Blocked: nil, Warnings: nil, NeedsKey: nil, Manual: nil}
	ext := ".zip"
	switch o.Target {
	case TargetModrinth:
		ext = ".mrpack"
	case TargetCurseForge, TargetServer:
	case TargetPackdex:
		report.NeedsKey, report.Manual = NeedsKey(o.Lock)
	default:
		return report, failf(model.CodeUsage, "Use modrinth, curseforge, server or packdex", "unknown export target %q", o.Target)
	}

	p, err := makePlan(o, &report)
	if err != nil {
		return report, err
	}
	if err := verdict(o, &report); err != nil {
		return report, err
	}
	if o.Check {
		return report, nil
	}

	out := o.OutDir
	if out == "" {
		out = filepath.Join(o.PackDir, "dist")
	}
	name := fmt.Sprintf("%s-%s-%s%s", Slug(o.Manifest.Name), safeName(o.Manifest.Version), o.Target, ext)

	var entries []zipEntry
	switch o.Target {
	case TargetModrinth:
		entries, err = buildMrpack(ctx, o, p)
	case TargetCurseForge:
		entries, err = buildCurseForge(ctx, o, p)
	case TargetServer:
		entries, err = buildServer(ctx, o, p, report.Bundled)
	case TargetPackdex:
		entries, err = buildPackdex(ctx, o, p)
	}
	if err != nil {
		return report, err
	}
	if err := os.MkdirAll(out, 0o750); err != nil {
		return report, fmt.Errorf("create output folder: %w", err)
	}
	target := filepath.Join(out, name)
	if err := writeZip(target, entries); err != nil {
		return report, err
	}
	if err := writeAtomic(filepath.Join(out, "bundled.md"), bundledMarkdown(report.Bundled)); err != nil {
		return report, err
	}
	report.Output = target
	return report, nil
}

// makePlan decides, without any network or writing, what each entry becomes.
func makePlan(o ExportOptions, report *Report) (plan, error) {
	p := plan{items: nil, files: map[string][]localFile{}}
	paths, taken := map[string]string{}, map[string]string{}
	var unproven []string
	for _, key := range sortedKeys(o.Lock.Entries) {
		entry := o.Lock.Entries[key]
		installed := entry.File()
		installed.Source = entry.Source
		if err := model.CheckFilename(installed.Filename); err != nil {
			return p, fmt.Errorf("entry %s: %w", key, err)
		}
		folded := model.FoldPath(entry.Path())
		paths[folded] = key

		rule, _, _ := o.Manifest.Find(key)
		side := entry.EffectiveSide(o.Manifest, key)
		switch {
		case o.Target == TargetCurseForge && !side.On(model.SideClient):
			continue
		case o.Target == TargetServer && (entry.Type != model.TypeMod || !side.On(model.SideServer)):
			continue
		}

		// A pack may have a client and a server entry with the same path, which a
		// packdex archive keeps apart. The lock is valid, so no side has both.
		if other, ok := taken[folded]; ok && o.Target != TargetPackdex {
			return p, failf(model.CodeConflict, "Remove one of them", "%s and %s both install to %s", other, key, entry.Path())
		}
		taken[folded] = key

		it := item{key: key, entry: entry, rule: rule, side: side, ref: installed, bundle: true}
		if ref, ok := reference(o.Target, entry); ok {
			it.ref, it.bundle = ref, false
			if err := model.CheckFilename(ref.Filename); err != nil {
				return p, fmt.Errorf("entry %s: %w", key, err)
			}
		}
		// A packdex archive installs the locked file, whatever its counterpart is.
		if o.Target != TargetPackdex && (entry.Pairing == model.PairSize || entry.Pairing == model.PairPending) {
			unproven = append(unproven, key)
		}
		if it.bundle {
			decideBundle(report, it)
		}
		p.items = append(p.items, it)
	}
	// One warning for all: a freshly imported pack is pending throughout.
	if len(unproven) > 0 {
		report.Warnings = append(report.Warnings, model.Warning{
			Code:    WarnPairing,
			Message: "pairing is size or pending, so the platforms' files are not proven identical: " + strings.Join(unproven, ", "),
			Entries: unproven,
		})
	}
	if err := collectFiles(o, &p, paths); err != nil {
		return p, err
	}
	return p, routeOptions(o, &p, report)
}

func decideBundle(report *Report, it item) {
	var distribution *bool
	if record, ok := it.entry.Files[model.CurseForge]; ok {
		distribution = record.Distribution
	}
	decision, reason := license.Decide(license.Input{
		Redistribute: it.rule.Redistribute,
		Distribution: distribution,
		Source:       it.entry.Source,
		License:      it.entry.License,
	})
	if decision == license.Stop {
		report.Blocked = append(report.Blocked, Blocked{Key: it.key, Reason: reason})
		return
	}
	if decision == license.BundleWarn {
		report.warn(WarnBundled, it.key, fmt.Sprintf("%s is bundled: %s", it.key, reason))
	}
	file := it.path()
	if report.Target == TargetPackdex {
		file = it.ref.Path
	} else if it.rule.Optional && report.Target != TargetServer {
		report.warn(WarnOptionalBundled, it.key, it.key+" is optional, but a bundled file is always installed")
	}
	report.Bundled = append(report.Bundled, Bundled{
		Key:     it.key,
		Name:    it.entry.Name,
		File:    file,
		License: it.entry.License,
		Link:    projectLink(it.entry),
	})
}

// verdict turns the collected findings into the error that stops the export.
func verdict(o ExportOptions, report *Report) error {
	if o.Target == TargetCurseForge && o.Lock.Minecraft == "1.20.1" {
		report.Warnings = append(report.Warnings, model.Warning{
			Code:    WarnLoaderID,
			Message: "the CurseForge loader ID for Minecraft 1.20.1 is unverified; test the zip in the CurseForge app",
			Entries: nil,
		})
	}
	if len(report.Blocked) > 0 {
		keys := make([]string, 0, len(report.Blocked))
		reasons := make([]string, 0, len(report.Blocked))
		for _, b := range report.Blocked {
			keys = append(keys, b.Key)
			reasons = append(reasons, b.Key+" ("+b.Reason+")")
		}
		return &model.Error{
			Code:    model.CodeBundleBlocked,
			Message: "these entries may not be bundled: " + strings.Join(reasons, ", "),
			Hint:    "Set redistribute = true for an entry only if you have permission to redistribute it",
			Entries: keys,
			Err:     nil,
		}
	}
	if !o.Strict {
		return nil
	}
	var keys []string
	for _, w := range report.Warnings {
		// The loader ID note is about packdex itself; strict cannot fix it.
		switch w.Code {
		case WarnLoaderID:
		case WarnOptions, gameopts.WarnNoVersion:
			keys = append(keys, gameopts.Filename)
		default:
			keys = append(keys, w.Entries...)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	slices.Sort(keys)
	return &model.Error{
		Code:    model.CodeStrict,
		Message: "strict mode: there are warnings for " + strings.Join(slices.Compact(keys), ", "),
		Hint:    "Resolve the warnings or export without --strict",
		Entries: slices.Compact(keys),
		Err:     nil,
	}
}

func (r *Report) warn(code model.Code, key, message string) {
	r.Warnings = append(r.Warnings, model.Warning{Code: code, Message: message, Entries: []string{key}})
}

// reference returns the record a target can point at instead of bundling.
func reference(target Target, e lock.Entry) (model.FileRef, bool) {
	var none model.FileRef
	switch target {
	case TargetPackdex:
		ref := e.File()
		ref.Source = e.Source
		return ref, e.Source != model.Local
	case TargetCurseForge:
		ref, ok := e.Files[model.CurseForge]
		ref.Source = model.CurseForge
		return ref, ok
	case TargetModrinth:
		if ref, ok := e.Files[model.Modrinth]; ok && downloadable(ref.URL) {
			ref.Source = model.Modrinth
			return ref, true
		}
		if e.Source == model.GitHub || e.Source == model.URL {
			ref := e.File()
			ref.Source = e.Source
			return ref, downloadable(ref.URL)
		}
	}
	return none, false
}

// downloadable reports whether an .mrpack may point at raw. Modrinth accepts
// only its own CDN, GitHub and GitLab.
func downloadable(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return false
	}
	switch u.Host {
	case "cdn.modrinth.com", "github.com", "raw.githubusercontent.com", "gitlab.com":
		return true
	}
	return false
}

// projectLink is the human page of an entry, preferring the installed source.
func projectLink(e lock.Entry) string {
	for _, source := range []model.Source{e.Source, model.Modrinth, model.CurseForge} {
		ref, ok := e.Files[source]
		if !ok {
			continue
		}
		switch source {
		case model.Modrinth:
			return "https://modrinth.com/" + string(e.Type) + "/" + url.PathEscape(ref.ProjectID)
		case model.CurseForge:
			return "https://www.curseforge.com/projects/" + url.PathEscape(ref.ProjectID)
		case model.GitHub:
			return "https://github.com/" + ref.Repo
		case model.URL:
			u, err := url.Parse(ref.URL)
			if err != nil {
				return ""
			}
			// Queries and user info can carry tokens.
			u.User, u.RawQuery, u.Fragment = nil, "", ""
			return u.String()
		}
	}
	return ""
}

// collectFiles lists files/ and rejects symlinks and clashes with entries.
func collectFiles(o ExportOptions, p *plan, installed map[string]string) error {
	root := filepath.Join(o.PackDir, "files")
	for _, side := range []string{"common", "client", "server"} {
		dir := filepath.Join(root, side)
		for _, parent := range []string{root, dir} {
			if info, err := os.Lstat(parent); err == nil && info.Mode()&fs.ModeSymlink != 0 {
				return failf(model.CodeUnsafePath, "Replace the link with a folder", "%s is a symlink", parent)
			}
		}
		if _, err := os.Lstat(dir); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(dir, func(abs string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, err := filepath.Rel(dir, abs)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if !d.Type().IsRegular() {
				return failf(model.CodeUnsafePath, "Replace it with a regular file", "files/%s/%s is not a regular file", side, rel)
			}
			if ignoredFile(d.Name()) {
				return nil
			}
			if err := model.CheckRelPath(rel); err != nil {
				return err
			}
			if key, ok := installed[model.FoldPath(rel)]; ok {
				return failf(model.CodeConflict, "Remove the file or the entry", "files/%s/%s has the same path as the entry %s", side, rel, key)
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			p.files[side] = append(p.files[side], localFile{rel: rel, abs: abs, data: nil, exec: info.Mode()&0o111 != 0})
			return nil
		})
		if err != nil {
			return fmt.Errorf("read files/%s: %w", side, err)
		}
	}
	return nil
}

func ignoredFile(name string) bool {
	return name == ".DS_Store" || name == "Thumbs.db" || name == ".gitkeep"
}
