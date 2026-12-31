package pkgio

import (
	"context"
	"crypto/md5"  //nolint:gosec // packwiz indexes may use MD5; this only matches what the pack says
	"crypto/sha1" //nolint:gosec // platforms identify files by SHA-1; the lock stores SHA-512
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"maps"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/rigerc/packdex/internal/jar"
	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/lock"
	"github.com/rigerc/packdex/internal/manifest"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

// ImportOptions supplies the services an import needs.
type ImportOptions struct {
	Modrinth   platform.Platform
	CurseForge platform.Platform // nil without an API key
	Fetcher    Fetcher           // downloads files whose hashes are not known
	TempDir    string            // parent of the staging folder; "" is the system default
	Limits     Limits            // zero fields use the SPEC 6.5 limits
}

// Imported is a pack read from another format, not yet written anywhere.
// Close releases its staged files.
type Imported struct {
	Manifest *manifest.Manifest
	Lock     *lock.Lock
	Files    []File
	Warnings []model.Warning
	// Unlocked are CurseForge entries of the manifest that are not in the lock,
	// because locking them needs an API key.
	Unlocked []string

	stage string
	// The files of a packdex archive as they were, which Write keeps.
	manifestData, lockData []byte
}

// File is a file the pack carries itself, under files/ or jars/.
type File struct {
	Path   string // slash path in the pack folder
	staged string
	exec   bool
}

// Close removes the staged files. Write cannot be used afterwards.
func (im *Imported) Close() error {
	if err := os.RemoveAll(im.stage); err != nil {
		return fmt.Errorf("remove staging folder: %w", err)
	}
	return nil
}

// Import reads a packdex archive, an .mrpack, a CurseForge zip, or a packwiz
// folder or zip.
func Import(ctx context.Context, source string, o ImportOptions) (*Imported, error) {
	src, err := openSource(source, o.Limits)
	if err != nil {
		return nil, err
	}
	defer src.close()
	if src.has(manifest.Filename) {
		if !src.isDir() {
			return build(o, src, (*builder).packdex)
		}
		if !src.has("pack.toml") {
			return nil, failf(model.CodeUsage, "Work in it, or copy the folder", "%s is a packdex pack already", source)
		}
	}
	if o.Modrinth == nil {
		return nil, failf(model.CodeInternal, "", "import needs the Modrinth platform")
	}
	return build(o, src, func(b *builder) error { return b.read(ctx) })
}

// build stages what read takes from src.
func build(o ImportOptions, src *source, read func(*builder) error) (*Imported, error) {
	stage, err := os.MkdirTemp(o.TempDir, "packdex-import-*")
	if err != nil {
		return nil, fmt.Errorf("create staging folder: %w", err)
	}
	b := newBuilder(o, src, stage)
	if err := read(b); err != nil {
		_ = os.RemoveAll(stage)
		return nil, err
	}
	return b.out, nil
}

// builder collects the manifest, lock and files of one import.
type builder struct {
	opts  ImportOptions
	src   *source
	out   *Imported
	paths map[string]string // folded game path to what installs there
	// deps holds the declared dependencies by key until all keys are known.
	deps     map[string][]platform.Dependency
	projects map[string]string // source and project ID to key
	staged   int
}

func newBuilder(o ImportOptions, src *source, stage string) *builder {
	out := &Imported{
		Manifest: &manifest.Manifest{
			Format:             1,
			Name:               "",
			Version:            "",
			Summary:            "",
			Authors:            nil,
			License:            "",
			Minecraft:          "",
			AcceptMinecraft:    nil,
			ServerModsOnClient: false,
			Loader:             model.Loader{Name: "", Version: ""},
			Targets:            []model.Source{model.Modrinth, model.CurseForge},
			Prefer:             []model.Source{model.Modrinth, model.CurseForge},
			Mods:               map[string]manifest.Entry{},
			ResourcePacks:      map[string]manifest.Entry{},
			Shaders:            map[string]manifest.Entry{},
		},
		Lock:     &lock.Lock{Minecraft: "", Loader: model.Loader{Name: "", Version: ""}, Entries: map[string]lock.Entry{}},
		Files:    nil,
		Warnings: nil,
		Unlocked: nil,
		stage:    stage,

		manifestData: nil, lockData: nil,
	}
	return &builder{
		opts: o, src: src, out: out, staged: 0,
		paths:    map[string]string{},
		deps:     map[string][]platform.Dependency{},
		projects: map[string]string{},
	}
}

func (b *builder) read(ctx context.Context) error {
	var err error
	switch {
	case b.src.has("modrinth.index.json") && !b.src.isDir():
		err = b.mrpack(ctx)
	case b.src.has("manifest.json") && !b.src.isDir():
		err = b.curseForge(ctx)
	default:
		err = b.packwiz(ctx)
	}
	if err != nil {
		return err
	}
	return b.finish()
}

func invalid(format string, args ...any) *model.Error {
	return failf(model.CodeImportInvalid, "Check that the pack is complete and supported", format, args...)
}

func (b *builder) warn(message string, entries ...string) {
	b.out.Warnings = append(b.out.Warnings, model.Warning{Code: WarnImport, Message: message, Entries: entries})
}

// findLoader finds the loader that a pack names among its versions, by the key
// that the format uses for it. Any other loader is an error, and so are two; one without a
// version has an empty Version.
func findLoader(versions map[string]string, key func(loader.Loader) string) (model.Loader, error) {
	found := model.Loader{Name: "", Version: ""}
	for _, name := range slices.Sorted(maps.Keys(versions)) {
		if name == "minecraft" {
			continue
		}
		i := slices.IndexFunc(loader.All(), func(l loader.Loader) bool { return key(l) == name })
		if i < 0 {
			return found, invalid("the pack needs %s; only %s are supported", strconv.Quote(name), loader.Supported())
		}
		if found.Name != "" {
			return found, severalLoaders()
		}
		found = model.Loader{Name: loader.All()[i].Name(), Version: versions[name]}
	}
	return found, nil
}

func severalLoaders() error {
	return invalid("the pack names several loaders; packdex packs have one")
}

// setVersions records Minecraft and the loader, and fills the pack identity.
func (b *builder) setVersions(name, version, minecraft string, packLoader model.Loader) error {
	if err := model.CheckMinecraft(minecraft); err != nil {
		e := invalid("the pack is for Minecraft %q; 1.20.1 or later is needed", minecraft)
		e.Err = err
		return e
	}
	packLoader.Version = strings.TrimPrefix(packLoader.Version, "1.20.1-")
	if packLoader.Version == "" {
		return invalid("the pack does not name a %s version", loader.Supported())
	}
	if err := loader.CheckLine(packLoader.Name, minecraft, packLoader.Version); err != nil {
		e := invalid("the pack names %s %q, which is not a version for Minecraft %q", loader.Display(packLoader.Name), packLoader.Version, minecraft)
		e.Err = err
		return e
	}
	m, l := b.out.Manifest, b.out.Lock
	m.Name = truncate(name, 100)
	if m.Name == "" {
		m.Name = "Imported pack"
	}
	m.Version = truncate(version, 64)
	if m.Version == "" {
		m.Version = "0.1.0"
	}
	m.Minecraft, l.Minecraft = minecraft, minecraft
	m.Loader, l.Loader = packLoader, packLoader
	return nil
}

func truncate(s string, runes int) string {
	r := []rune(s)
	return string(r[:min(len(r), runes)])
}

// incoming is one entry about to be added.
type incoming struct {
	slug  string
	entry lock.Entry
	rule  manifest.Entry
	deps  []platform.Dependency
	// unlocked leaves the entry out of the lock.
	unlocked bool
}

// newIncoming starts an entry. side is what the platform detected, wanted what
// the imported pack says ("" when it says nothing).
func newIncoming(typ model.Type, slug, name, version string, ref model.FileRef, detected, wanted model.Side) incoming {
	if detected == "" {
		detected = model.SideBoth
		if typ != model.TypeMod {
			detected = model.SideClient
		}
	}
	pairing := model.PairNone
	if ref.Source == model.Modrinth || ref.Source == model.CurseForge {
		pairing = model.PairPending
	}
	if name == "" {
		name = ref.Filename
	}
	if version == "" {
		version = strings.TrimSuffix(ref.Filename, path.Ext(ref.Filename))
	}
	var rule manifest.Entry
	if wanted != "" && wanted != detected {
		rule.Side = wanted
	}
	return incoming{
		slug: slug,
		entry: lock.Entry{
			Type:         typ,
			Minecraft:    "",
			Name:         name,
			Version:      version,
			Side:         detected,
			Source:       ref.Source,
			Request:      nil,
			Dependencies: []string{},
			ModDexID:     0,
			Mods:         nil,
			NestedMods:   nil,
			Requirements: nil,
			License:      "",
			Pairing:      pairing,
			Files:        map[model.Source]model.FileRef{ref.Source: ref},
		},
		rule:     rule,
		deps:     nil,
		unlocked: false,
	}
}

func (b *builder) add(in incoming) (string, error) {
	e := in.entry
	ref := e.File()
	if err := model.CheckFilename(ref.Filename); err != nil {
		return "", err
	}
	if err := b.claim(e.Path(), "another entry"); err != nil {
		return "", err
	}
	taken := func(key string) bool { _, _, ok := b.out.Manifest.Find(key); return ok }
	key, err := model.KeyFromSlug(in.slug, taken)
	if err != nil {
		key, err = model.KeyFromSlug(string(e.Type), taken)
	}
	if err != nil {
		return "", fmt.Errorf("name the entry for %s: %w", ref.Filename, err)
	}
	b.paths[model.FoldPath(e.Path())] = key

	// A platform slug that differs from the key has to be written down.
	project := ""
	if in.slug != key {
		project = in.slug
		if n := len(project); n < 3 || n > 64 || strings.ContainsAny(project, " /\t") {
			project = ref.ProjectID
		}
	}
	switch e.Source {
	case model.Modrinth:
		in.rule.Modrinth = project
	case model.CurseForge:
		in.rule.Source, in.rule.CurseForge = model.CurseForge, ""
		// An unlocked entry was not looked up, so its slug is only a guess.
		if project != "" || in.unlocked {
			in.rule.CurseForge = ref.ProjectID
		}
	default:
		in.rule.Source = e.Source
	}
	b.out.Manifest.Table(e.Type)[key] = in.rule
	if in.unlocked {
		b.out.Unlocked = append(b.out.Unlocked, key)
		return key, nil
	}
	request := in.rule.Request
	e.Request = &request
	b.out.Lock.Entries[key] = e
	if ref.ProjectID != "" {
		b.projects[string(e.Source)+":"+ref.ProjectID] = key
		b.deps[key] = in.deps
	}
	return key, nil
}

// claim reserves a path in the game folder.
func (b *builder) claim(gamePath, what string) error {
	folded := model.FoldPath(gamePath)
	if other, ok := b.paths[folded]; ok {
		return invalid("two files would be installed as %s (one is %s)", gamePath, other)
	}
	b.paths[folded] = what
	return nil
}

// finish links dependencies, orders files and checks the result.
func (b *builder) finish() error {
	for key, deps := range b.deps {
		e := b.out.Lock.Entries[key]
		keys := []string{}
		for _, d := range deps {
			other, ok := b.projects[string(e.Source)+":"+d.ProjectID]
			if d.Kind == platform.DependencyRequired && ok && other != key {
				keys = append(keys, other)
			}
		}
		slices.Sort(keys)
		e.Dependencies = slices.Compact(keys)
		b.out.Lock.Entries[key] = e
	}
	slices.SortFunc(b.out.Files, func(x, y File) int { return strings.Compare(x.Path, y.Path) })
	// SPEC 4.1: a file under files/ may not take the path of an entry.
	for _, f := range b.out.Files {
		parts := strings.SplitN(f.Path, "/", 3)
		if parts[0] != "files" || len(parts) < 3 {
			continue
		}
		if key, ok := b.paths[model.FoldPath(parts[2])]; ok {
			return invalid("%s has the same path as the entry %s", f.Path, key)
		}
	}
	// Rendering validates the manifest, so Write cannot fail on its content.
	if _, err := manifest.Render(b.out.Manifest); err != nil {
		e := invalid("the pack holds values that packdex.toml does not accept")
		e.Err = err
		return e
	}
	if err := lock.Validate(b.out.Lock, b.out.Manifest); err != nil {
		e := invalid("the imported pack is not consistent")
		e.Err = err
		return e
	}
	return nil
}

// stagePath returns a fresh file name in the staging folder. Names from the
// imported pack never become paths on disk before Write.
func (b *builder) stagePath() string {
	b.staged++
	return filepath.Join(b.out.stage, fmt.Sprintf("%06d", b.staged))
}

// extract copies a file of the source into the staging folder.
func (b *builder) extract(name string) (string, error) {
	staged := b.stagePath()
	f, err := os.OpenFile(staged, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // a name the importer chose
	if err != nil {
		return "", fmt.Errorf("stage %s: %w", name, err)
	}
	err = b.src.copy(f, name)
	if cerr := f.Close(); err == nil && cerr != nil {
		err = fmt.Errorf("stage %s: %w", name, cerr)
	}
	return staged, err
}

// keep adds a staged file to the pack at packPath.
func (b *builder) keep(packPath, staged string) error {
	if err := model.CheckRelPath(packPath); err != nil {
		return err
	}
	folded := "pack:" + model.FoldPath(packPath)
	if _, ok := b.paths[folded]; ok {
		return invalid("the pack holds %s twice", packPath)
	}
	b.paths[folded] = packPath
	b.out.Files = append(b.out.Files, File{Path: packPath, staged: staged, exec: false})
	return nil
}

func digest(format string, r io.Reader) (string, error) {
	var h hash.Hash
	switch strings.ToLower(format) {
	case "sha1":
		h = sha1.New() //nolint:gosec // matching only
	case "sha256":
		h = sha256.New()
	case "sha512":
		h = sha512.New()
	case "md5":
		h = md5.New() //nolint:gosec // matching only
	case "murmur2":
		hashes, _, err := jar.HashAll(r)
		if err != nil {
			return "", fmt.Errorf("hash: %w", err)
		}
		return fmt.Sprintf("%d", hashes.Fingerprint), nil
	default:
		return "", invalid("unknown hash format %q", format)
	}
	if _, err := io.Copy(h, r); err != nil {
		return "", fmt.Errorf("hash: %w", err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// checkFile compares a file on disk with a declared hash.
func checkFile(file, format, want, what string) error {
	f, err := os.Open(file) //nolint:gosec // a staged or cached file
	if err != nil {
		return fmt.Errorf("verify %s: %w", what, err)
	}
	defer func() { _ = f.Close() }()
	got, err := digest(format, f)
	if err != nil {
		return err
	}
	if !strings.EqualFold(got, want) {
		return failf(model.CodeIntegrity, "The pack or the download is damaged", "%s does not match its %s hash", what, format)
	}
	return nil
}

var githubRepo = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)

// webRef describes a plain download as a github or url record with the request
// that reproduces it. The hashes and size of ref must be set.
func webRef(raw string, ref model.FileRef) (model.FileRef, manifest.Entry, error) {
	var rule manifest.Entry
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return ref, rule, invalid("%s has a download address that is not a plain https URL", ref.Filename)
	}
	ref.URL = encodeURL(raw)
	parts := strings.Split(strings.TrimPrefix(u.EscapedPath(), "/"), "/")
	if u.Host == "github.com" && len(parts) == 6 && parts[2] == "releases" && parts[3] == "download" {
		repo := parts[0] + "/" + parts[1]
		tag, terr := url.PathUnescape(parts[4])
		asset, aerr := url.PathUnescape(parts[5])
		if githubRepo.MatchString(repo) && terr == nil && aerr == nil && u.RawQuery == "" {
			ref.Source, ref.Repo, ref.Tag = model.GitHub, repo, tag
			rule.Repo, rule.Tag = repo, tag
			rule.Asset = strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`).Replace(asset)
			return ref, rule, nil
		}
	}
	ref.Source = model.URL
	rule.URL, rule.SHA512 = ref.URL, ref.Hashes.SHA512
	return ref, rule, nil
}

// lookupProjects fetches names, types, sides and licenses in bulk.
func lookupProjects(ctx context.Context, p platform.Platform, ids []string) (map[string]platform.Project, error) {
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if len(ids) == 0 {
		return map[string]platform.Project{}, nil
	}
	found, err := p.Projects(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("look up projects: %w", err)
	}
	return found, nil
}
