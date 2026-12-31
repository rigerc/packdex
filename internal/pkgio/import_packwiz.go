package pkgio

import (
	"context"
	"fmt"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

type pwPack struct {
	Name        string `toml:"name"`
	Author      string `toml:"author"`
	Version     string `toml:"version"`
	Description string `toml:"description"`
	Index       struct {
		File   string `toml:"file"`
		Format string `toml:"hash-format"`
		Hash   string `toml:"hash"`
	} `toml:"index"`
	Versions map[string]string `toml:"versions"`
	Options  struct {
		AcceptableVersions []string `toml:"acceptable-game-versions"`
	} `toml:"options"`
}

type pwIndex struct {
	Format string        `toml:"hash-format"`
	Files  []pwIndexFile `toml:"files"`
}

type pwIndexFile struct {
	File     string `toml:"file"`
	Alias    string `toml:"alias"`
	Format   string `toml:"hash-format"`
	Hash     string `toml:"hash"`
	Metafile bool   `toml:"metafile"`
}

type pwMod struct {
	Name     string `toml:"name"`
	Filename string `toml:"filename"`
	Side     string `toml:"side"`
	Pin      bool   `toml:"pin"`
	Download struct {
		URL    string `toml:"url"`
		Format string `toml:"hash-format"`
		Hash   string `toml:"hash"`
		Mode   string `toml:"mode"`
	} `toml:"download"`
	Option struct {
		Optional    bool   `toml:"optional"`
		Default     bool   `toml:"default"`
		Description string `toml:"description"`
	} `toml:"option"`
	Update struct {
		Modrinth *struct {
			ModID   string `toml:"mod-id"`
			Version string `toml:"version"`
		} `toml:"modrinth"`
		CurseForge *struct {
			FileID    int64 `toml:"file-id"`
			ProjectID int64 `toml:"project-id"`
		} `toml:"curseforge"`
	} `toml:"update"`
}

// pwEntry is a metafile with what was resolved for it.
type pwEntry struct {
	mod      pwMod
	gamePath string // folder of the metafile plus the declared filename
	typ      model.Type
	slug     string
	ref      model.FileRef
	rule     model.Source // source of ref, or "" for a plain download
	release  platform.Release
	twin     *platform.Release // the same file on Modrinth, looked up without a CurseForge key
	unlocked bool              // a CurseForge file that nothing can describe without a key
}

// onCurseForge reports whether the metafile names a CurseForge file. A Modrinth
// record goes first, as in resolveMeta.
func (e *pwEntry) onCurseForge() bool {
	if e.mod.Update.Modrinth != nil && e.typ != "" {
		return false
	}
	return e.mod.Update.CurseForge != nil && e.typ != "" || e.mod.Download.Mode == "metadata:curseforge"
}

func (b *builder) readToml(name string, into *pwPack) error {
	data, err := b.src.bytes(name)
	if err != nil {
		return err
	}
	if err := toml.Unmarshal(data, into); err != nil {
		e := invalid("%s is not valid TOML", name)
		e.Err = err
		return e
	}
	return nil
}

func (b *builder) packwiz(ctx context.Context) error {
	if !b.src.has("pack.toml") {
		return invalid("this is not an .mrpack, CurseForge zip or packwiz pack")
	}
	var pack pwPack
	if err := b.readToml("pack.toml", &pack); err != nil {
		return err
	}
	packLoader, err := findLoader(pack.Versions, loader.Loader.Name)
	if err != nil {
		return err
	}
	if err := b.setVersions(pack.Name, pack.Version, pack.Versions["minecraft"], packLoader); err != nil {
		return err
	}
	b.out.Manifest.Summary = truncate(pack.Description, 256)
	if pack.Author != "" {
		b.out.Manifest.Authors = []string{pack.Author}
	}
	b.packwizVersions(pack.Options.AcceptableVersions)
	metafiles, err := b.packwizIndex(pack)
	if err != nil {
		return err
	}
	return b.packwizMods(ctx, metafiles)
}

// packwizVersions takes over the other Minecraft versions that packwiz accepts
// files for. packwiz puts the most preferred one last.
func (b *builder) packwizVersions(versions []string) {
	m := b.out.Manifest
	var dropped []string
	for _, v := range slices.Backward(versions) {
		switch {
		case v == m.Minecraft || slices.Contains(m.AcceptMinecraft, v):
		case model.IsMinecraftVersion(v):
			m.AcceptMinecraft = append(m.AcceptMinecraft, v)
			m.Format = manifest.FormatAccept
		default:
			dropped = append(dropped, strconv.Quote(v))
		}
	}
	if len(dropped) > 0 {
		b.warn("acceptable-game-versions has values that are not releases, which were dropped: " + strings.Join(dropped, ", "))
	}
}

// acceptedVersion is the version of accept_minecraft that a release is for, or
// "" when it is for the pack's own or for none.
func (b *builder) acceptedVersion(r platform.Release) string {
	m := b.out.Manifest
	if slices.Contains(r.Minecraft, m.Minecraft) {
		return ""
	}
	for _, v := range m.AcceptMinecraft {
		if slices.Contains(r.Minecraft, v) {
			return v
		}
	}
	return ""
}

// packwizIndex verifies the indexed files, keeps the ordinary ones and returns
// the parsed metafiles.
func (b *builder) packwizIndex(pack pwPack) ([]*pwEntry, error) {
	name := pack.Index.File
	if name == "" {
		name = "index.toml"
	}
	if err := model.CheckRelPath(name); err != nil {
		return nil, err
	}
	data, err := b.src.bytes(name)
	if err != nil {
		return nil, err
	}
	if pack.Index.Hash == "" {
		b.warn("pack.toml has no hash for the index, so it was not verified")
	} else if err := checkBytes(data, pack.Index.Format, pack.Index.Hash, name); err != nil {
		return nil, err
	}
	var index pwIndex
	if err := toml.Unmarshal(data, &index); err != nil {
		e := invalid("%s is not valid TOML", name)
		e.Err = err
		return nil, e
	}
	if len(index.Files) > b.src.limits.Files {
		return nil, invalid("the index lists more than %d files", b.src.limits.Files)
	}
	slices.SortStableFunc(index.Files, func(x, y pwIndexFile) int { return strings.Compare(x.File, y.File) })
	var metafiles []*pwEntry
	unhashed := false
	for _, f := range index.Files {
		// Checked before joining, which would hide any "..".
		if err := model.CheckRelPath(f.File); err != nil {
			return nil, err
		}
		file := path.Join(path.Dir(name), f.File)
		staged, err := b.extract(file)
		if err != nil {
			return nil, err
		}
		format := f.Format
		if format == "" {
			format = index.Format
		}
		if f.Hash == "" {
			unhashed = true
		} else if err := checkFile(staged, format, f.Hash, file); err != nil {
			return nil, err
		}
		dest := f.File
		if f.Alias != "" {
			dest = f.Alias
		}
		if f.Metafile {
			entry, err := b.metafile(file, dest)
			if err != nil {
				return nil, err
			}
			metafiles = append(metafiles, entry)
			continue
		}
		if ignoredFile(path.Base(dest)) {
			continue
		}
		if err := model.CheckRelPath(dest); err != nil {
			return nil, err
		}
		if err := b.keep("files/common/"+dest, staged); err != nil {
			return nil, err
		}
	}
	if unhashed {
		b.warn("some indexed files have no hash and were not verified")
	}
	return metafiles, nil
}

func checkBytes(data []byte, format, want, what string) error {
	got, err := digest(format, strings.NewReader(string(data)))
	if err != nil {
		return err
	}
	if !strings.EqualFold(got, want) {
		return failf(model.CodeIntegrity, "Run packwiz refresh in the source pack", "%s does not match its %s hash", what, format)
	}
	return nil
}

func (b *builder) metafile(file, dest string) (*pwEntry, error) {
	data, err := b.src.bytes(file)
	if err != nil {
		return nil, err
	}
	var mod pwMod
	if err := toml.Unmarshal(data, &mod); err != nil {
		e := invalid("%s is not valid TOML", file)
		e.Err = err
		return nil, e
	}
	if err := model.CheckFilename(mod.Filename); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	gamePath := path.Join(path.Dir(dest), mod.Filename)
	if err := model.CheckRelPath(gamePath); err != nil {
		return nil, err
	}
	entry := new(pwEntry)
	entry.mod, entry.gamePath = mod, gamePath
	entry.slug = strings.TrimSuffix(strings.TrimSuffix(path.Base(file), ".toml"), ".pw")
	entry.ref.Filename = mod.Filename
	for _, t := range model.Types() {
		if path.Dir(gamePath) == t.Folder() {
			entry.typ = t
		}
	}
	return entry, nil
}

// packwizMods resolves the metafiles and adds them as entries.
func (b *builder) packwizMods(ctx context.Context, entries []*pwEntry) error {
	downloads := map[string]model.FileRef{}
	all := platform.NeedsOf{}
	for _, e := range entries {
		// As in resolveMeta, Modrinth goes first.
		if mr := e.mod.Update.Modrinth; mr != nil && e.typ != "" {
			needs := all.On(model.Modrinth)
			needs.Releases = append(needs.Releases, mr.Version)
		} else if cf := e.mod.Update.CurseForge; cf != nil && e.onCurseForge() {
			needs := all.On(model.CurseForge)
			needs.Releases = append(needs.Releases, strconv.FormatInt(cf.FileID, 10))
		}
	}
	all.Warm(ctx, map[model.Source]platform.Platform{model.Modrinth: b.opts.Modrinth, model.CurseForge: b.opts.CurseForge})
	if err := b.findTwins(ctx, entries); err != nil {
		return err
	}
	for _, e := range entries {
		if err := b.resolveMeta(ctx, e); err != nil {
			return err
		}
		if e.needsDownload() {
			downloads[e.gamePath] = e.ref
		}
	}
	if len(downloads) > 0 {
		if b.opts.Fetcher == nil {
			return failf(model.CodeInternal, "", "no downloader for the listed files")
		}
		results, err := b.opts.Fetcher.FetchAll(ctx, downloads)
		if err != nil {
			return fmt.Errorf("download listed files: %w", err)
		}
		for _, e := range entries {
			result, ok := results[e.gamePath]
			if !ok {
				continue
			}
			want := e.mod.Download
			if want.Hash != "" {
				if err := checkFile(result.Path, want.Format, want.Hash, e.mod.Filename); err != nil {
					return err
				}
			}
			e.ref.Size, e.ref.Hashes = result.Size, result.Hashes
			if e.typ == "" {
				staged, err := b.stageCopy(result.Path)
				if err != nil {
					return err
				}
				b.warn(e.gamePath + " cannot be an entry, so it was downloaded into files/")
				dir := overrideDir{prefix: "", side: model.Side(e.mod.Side)}
				if dir.side != model.SideClient && dir.side != model.SideServer {
					dir.side = model.SideBoth
				}
				if err := b.keep("files/"+dir.folder()+"/"+e.gamePath, staged); err != nil {
					return err
				}
			}
		}
	}
	ids := map[model.Source][]string{}
	for _, e := range entries {
		if e.rule != "" && !e.unlocked {
			ids[e.rule] = append(ids[e.rule], e.ref.ProjectID)
		}
	}
	projects := map[model.Source]map[string]platform.Project{}
	for source, list := range ids {
		p := b.opts.Modrinth
		if source == model.CurseForge {
			p = b.opts.CurseForge
		}
		found, err := lookupProjects(ctx, p, list)
		if err != nil {
			return err
		}
		projects[source] = found
	}
	var described []string
	for _, e := range entries {
		if e.typ == "" {
			continue
		}
		key, err := b.addMeta(e, projects[e.rule][e.ref.ProjectID])
		if err != nil {
			return err
		}
		if e.mod.Option.Description != "" {
			described = append(described, key)
		}
	}
	if len(described) > 0 {
		b.warn("packdex.toml has no descriptions of optional entries, so these were dropped: "+strings.Join(described, ", "), described...)
	}
	if left := b.out.Unlocked; len(left) > 0 {
		slices.Sort(left)
		b.out.Warnings = append(b.out.Warnings, model.Warning{
			Code: model.CodeKeyMissing, Entries: left,
			Message: "not found on Modrinth, so a CurseForge API key is needed to lock them: " + strings.Join(left, ", ") +
				". Set CURSEFORGE_API_KEY and run packdex install, or remove them with packdex rm",
		})
	}
	return nil
}

// findTwins looks for the CurseForge files on Modrinth when there is no
// CurseForge key. packwiz stores their SHA-1, so a match is the same file.
func (b *builder) findTwins(ctx context.Context, entries []*pwEntry) error {
	if b.opts.CurseForge != nil {
		return nil
	}
	wanted := map[model.Hashes][]*pwEntry{}
	for _, e := range entries {
		if !e.onCurseForge() {
			continue
		}
		var h model.Hashes
		switch hash := strings.ToLower(e.mod.Download.Hash); strings.ToLower(e.mod.Download.Format) {
		case "sha1":
			h.SHA1 = hash
		case "sha512":
			h.SHA512 = hash
		}
		if h != (model.Hashes{SHA1: "", SHA512: "", Fingerprint: 0}) {
			wanted[h] = append(wanted[h], e)
		}
	}
	if len(wanted) == 0 {
		return nil
	}
	found, err := b.opts.Modrinth.ByHash(ctx, slices.Collect(maps.Keys(wanted)))
	if err != nil {
		return fmt.Errorf("look up CurseForge files on Modrinth: %w", err)
	}
	for h, release := range found {
		for _, e := range wanted[h] {
			if release.File.URL != "" && sameFile(release.File, e.mod) {
				e.twin = &release
			}
		}
	}
	return nil
}

// resolveMeta finds the platform record a metafile names.
func (b *builder) resolveMeta(ctx context.Context, e *pwEntry) error {
	mod := e.mod
	switch {
	case mod.Update.Modrinth != nil && e.typ != "":
		release, err := b.opts.Modrinth.Release(ctx, mod.Update.Modrinth.ModID, mod.Update.Modrinth.Version)
		if err != nil {
			return fmt.Errorf("look up %s: %w", mod.Filename, err)
		}
		// A version can hold several files; a different primary file means the
		// pack lists a secondary one, which only its URL can describe.
		if !sameFile(release.File, mod) {
			break
		}
		e.release, e.ref, e.rule = release, release.File, model.Modrinth
		e.ref.Source, e.ref.Filename = model.Modrinth, mod.Filename
		return nil
	case e.onCurseForge():
		if mod.Update.CurseForge == nil {
			return invalid("%s has no CurseForge IDs", mod.Filename)
		}
		project, file := strconv.FormatInt(mod.Update.CurseForge.ProjectID, 10), strconv.FormatInt(mod.Update.CurseForge.FileID, 10)
		if b.opts.CurseForge == nil {
			return e.withoutKey(project, file)
		}
		release, err := b.opts.CurseForge.Release(ctx, project, file)
		if err != nil {
			return fmt.Errorf("look up %s: %w", mod.Filename, err)
		}
		e.release, e.ref, e.rule = release, release.File, model.CurseForge
		e.ref.Source, e.ref.Filename = model.CurseForge, mod.Filename
		return nil
	}
	if mod.Download.URL == "" {
		return invalid("%s has no download address", mod.Filename)
	}
	e.ref.Source, e.ref.URL = model.URL, mod.Download.URL
	switch strings.ToLower(mod.Download.Format) {
	case "sha1":
		e.ref.Hashes.SHA1 = strings.ToLower(mod.Download.Hash)
	case "sha512":
		e.ref.Hashes.SHA512 = strings.ToLower(mod.Download.Hash)
	}
	return nil
}

// withoutKey uses the file's twin on Modrinth, else leaves the entry unlocked.
func (e *pwEntry) withoutKey(project, file string) error {
	switch {
	case e.twin != nil:
		e.release, e.ref = *e.twin, e.twin.File
		e.ref.Source, e.ref.Filename = model.Modrinth, e.mod.Filename
		if e.typ != "" {
			e.rule = model.Modrinth
		}
	case e.typ == "":
		// It would have to be downloaded into files/, so there is nothing to
		// write down for later.
		return failf(model.CodeKeyMissing, "Set CURSEFORGE_API_KEY", "%s is a CurseForge file, which needs an API key", e.mod.Filename)
	default:
		e.rule, e.unlocked = model.CurseForge, true
		e.ref.Source, e.ref.ProjectID, e.ref.FileID = model.CurseForge, project, file
	}
	return nil
}

// sameFile reports whether the record can be the file the metafile locks.
func sameFile(ref model.FileRef, mod pwMod) bool {
	want := mod.Download.Hash
	switch strings.ToLower(mod.Download.Format) {
	case "sha1":
		return strings.EqualFold(ref.Hashes.SHA1, want)
	case "sha512":
		return strings.EqualFold(ref.Hashes.SHA512, want)
	}
	// Verified after downloading.
	return ref.Filename == mod.Filename
}

// needsDownload is true when a hash is missing or can only be checked on disk.
func (e *pwEntry) needsDownload() bool {
	if e.unlocked {
		return false
	}
	switch e.rule {
	case model.Modrinth:
		format := strings.ToLower(e.mod.Download.Format)
		return e.mod.Download.Hash != "" && format != "sha1" && format != "sha512"
	default:
		return true
	}
}

func (b *builder) addMeta(e *pwEntry, project platform.Project) (string, error) {
	ref := e.ref
	side := model.Side("")
	switch e.mod.Side {
	case "client":
		side = model.SideClient
	case "server":
		side = model.SideServer
	case "both", "":
		side = model.SideBoth
	default:
		return "", invalid("%s has the unknown side %s", e.mod.Filename, strconv.Quote(e.mod.Side))
	}
	slug, name := e.slug, e.mod.Name
	if project.Slug != "" {
		slug = project.Slug
	}
	var in incoming
	switch e.rule {
	case "":
		web, rule, err := webRef(e.mod.Download.URL, ref)
		if err != nil {
			return "", err
		}
		web.Hashes.SHA1, web.Hashes.Fingerprint = "", 0
		in = newIncoming(e.typ, slug, name, web.Tag, web, "", side)
		rule.Side = in.rule.Side
		in.rule = rule
		if e.mod.Pin {
			b.warn(e.mod.Filename+" is pinned, which a plain download already is", slug)
		}
	default:
		if e.rule == model.CurseForge {
			ref.URL = ""
			if ref.Distribution == nil {
				ref.Distribution = project.Distribution
			}
		}
		in = newIncoming(e.typ, slug, name, e.release.Version, ref, project.Side, side)
		in.entry.License, in.deps = project.License, e.release.Dependencies
		in.unlocked, in.entry.Minecraft = e.unlocked, b.acceptedVersion(e.release)
		if e.twin != nil {
			in.entry.Files[model.CurseForge] = e.curseForgeRecord()
			in.entry.Pairing = model.PairSHA1
		}
		// Without a lock entry only the pin says which file it is.
		if e.mod.Pin || e.unlocked {
			in.rule.Pin = ref.FileID
		}
	}
	if e.mod.Option.Optional {
		in.rule.Optional = true
		if !e.mod.Option.Default {
			off := false
			in.rule.Default = &off
		}
	}
	return b.add(in)
}

// curseForgeRecord describes the CurseForge copy of an entry's twin.
func (e *pwEntry) curseForgeRecord() model.FileRef {
	var ref model.FileRef
	ref.Source = model.CurseForge
	ref.ProjectID = strconv.FormatInt(e.mod.Update.CurseForge.ProjectID, 10)
	ref.FileID = strconv.FormatInt(e.mod.Update.CurseForge.FileID, 10)
	ref.Filename, ref.Size, ref.Hashes = e.mod.Filename, e.twin.File.Size, e.twin.File.Hashes
	return ref
}
