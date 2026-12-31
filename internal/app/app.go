// Package app has one function per packdex command. It wires the other packages
// together and neither prints nor exits; internal/cli does that.
package app

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/rigerc/packdex/internal/catalog"
	"github.com/rigerc/packdex/internal/catalog/direct"
	"github.com/rigerc/packdex/internal/catalog/moddex"
	"github.com/rigerc/packdex/internal/fetch"
	"github.com/rigerc/packdex/internal/httpx"
	"github.com/rigerc/packdex/internal/launcher"
	"github.com/rigerc/packdex/internal/loader"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
	"github.com/rigerc/packdex/internal/platform/curseforge"
	"github.com/rigerc/packdex/internal/platform/github"
	"github.com/rigerc/packdex/internal/platform/modrinth"
	"github.com/rigerc/packdex/internal/secrets"
	"github.com/rigerc/packdex/internal/sysmem"
	"github.com/rigerc/packdex/internal/userconfig"
)

// Endpoints override the service base URLs in tests. "" means the real one.
type Endpoints struct {
	ModDex     string
	Modrinth   string
	CurseForge string
	GitHub     string
	NeoForge   string
	Fabric     string
	Quilt      string
	Mojang     string
	// Transport replaces the HTTP transport of every client; nil is the default.
	Transport http.RoundTripper
}

// Deps is everything a command needs from outside.
type Deps struct {
	Version string
	Config  userconfig.Config
	// ConfigPath is where config.toml lives.
	ConfigPath string
	// Secrets is where credentials are saved. NewDeps sets one that refuses.
	Secrets secrets.Store
	// Platforms holds curseforge only when there is an API key.
	Platforms map[model.Source]platform.Platform
	// CurseForge is always set; without a key its calls fail with CodeKeyMissing.
	CurseForge *curseforge.Client
	GitHub     *github.Client
	Catalog    *catalog.Auto
	// Loader reads the version lists of the loaders; nil uses the
	// built-in table only.
	Loader *loader.Client
	Now    func() time.Time
	// ChoosePack asks which of several packs of a workspace to use and returns its
	// index; nil fails with CodePackAmbiguous.
	ChoosePack func(names []string) (int, error)
	// FoundPack hears which pack was used because the workspace has no other.
	FoundPack func(name string)

	// selected is the folder of the pack that SelectPack chose, or "".
	selected string
	// found holds the pack that a workspace gave for a working folder, so that one
	// run asks once and stays with one pack.
	found map[string]string

	// public is Modrinth without the user's token.
	public platform.Platform

	files    *httpx.Client
	cacheDir string
	// totalMemory is the memory of this computer in MiB, 0 when unknown.
	totalMemory func() int
	// endpoints keeps the test base URLs; only the ones the app reads later
	// are kept here.
	endpoints Endpoints
	// launchers overrides the launcher registry in tests; nil uses the real
	// adapters.
	launchers *launcher.Registry
}

// modrinthPerMinute stays below the 300 requests a minute that Modrinth allows an
// address, to leave some for the browser and other tools of the same user.
const modrinthPerMinute = 280

// curseforgePerMinute is a guess on the safe side: CurseForge does not say how
// many requests it allows, and blocks a key for some time when there are too many.
const curseforgePerMinute = 120

// NewDeps wires the real clients.
func NewDeps(version string, cfg userconfig.Config, configPath string, ep Endpoints) (*Deps, error) {
	cache := cfg.CacheDir
	if cache == "" {
		dir, err := os.UserCacheDir()
		if err != nil {
			return nil, &model.Error{Code: model.CodeInternal, Message: "cannot find the user cache folder", Hint: "Set cache_dir with packdex config set", Entries: nil, Err: err}
		}
		cache = filepath.Join(dir, "packdex")
	}
	agent := "packdex/" + version
	options := func(name string, retries int) httpx.Options {
		dir := ""
		if name != "" {
			dir = filepath.Join(cache, "http", name)
		}
		return httpx.Options{UserAgent: agent, Timeout: 0, Retries: retries, MaxRetryAfter: 0, PerMinute: 0, ResetHeader: "", CacheDir: dir, Transport: ep.Transport, Sleep: nil, Now: nil}
	}
	client := func(name string, retries int) *httpx.Client { return httpx.New(options(name, retries)) }

	limited := options("modrinth", 0)
	limited.PerMinute, limited.ResetHeader = modrinthPerMinute, "X-Ratelimit-Reset"
	mrClient := httpx.New(limited)
	mr := modrinth.New(mrClient, ep.Modrinth, cfg.Credentials.ModrinthToken)
	slow := options("curseforge", 0)
	slow.PerMinute = curseforgePerMinute
	cf := curseforge.New(httpx.New(slow), ep.CurseForge, cfg.Credentials.CurseForgeAPIKey)
	platforms := map[model.Source]platform.Platform{model.Modrinth: mr}
	if cfg.Credentials.CurseForgeAPIKey != "" {
		platforms[model.CurseForge] = cf
	}

	// Auto owns waiting and falling back, so this client must not retry.
	md := moddex.New(client("moddex", -1), ep.ModDex, cfg.Credentials.ModDexToken)
	md.Version = version
	auto := catalog.NewAuto(md, direct.New(platforms, []model.Source{model.Modrinth, model.CurseForge}),
		catalog.AutoOptions{Mode: catalog.Mode(cfg.Catalog), Timeout: 0, Sleep: nil, Now: nil, HasToken: cfg.Credentials.ModDexToken != ""})

	return &Deps{
		Version: version, Config: cfg, ConfigPath: configPath, Secrets: secrets.None{}, Platforms: platforms, CurseForge: cf,
		GitHub: github.New(client("github", 0), ep.GitHub, cfg.Credentials.GitHubToken), Catalog: auto,
		Loader: loader.New(client("", 0), loader.Endpoints{NeoForge: ep.NeoForge, Fabric: ep.Fabric, Quilt: ep.Quilt}), Now: time.Now,
		public: modrinth.New(mrClient, ep.Modrinth, ""),
		files:  client("", 0), cacheDir: cache, endpoints: ep, totalMemory: sysmem.Total,
	}, nil
}

// Fetcher returns a downloader. packDir resolves local jars and may be "".
func (d *Deps) Fetcher(packDir string) *fetch.Fetcher { return d.fetcher(packDir, nil) }

func (d *Deps) fetcher(packDir string, other *fallback) *fetch.Fetcher {
	manual := ""
	if packDir != "" {
		manual = filepath.Join(packDir, "jars")
	}
	openers := map[model.Source]fetch.Opener{
		model.Modrinth: d.Platforms[model.Modrinth], model.CurseForge: d.CurseForge,
		model.GitHub: d.GitHub, model.URL: urlOpener{d.files},
	}
	// Without a key Platforms has no CurseForge, and the client says so.
	if p := d.Platforms[model.CurseForge]; p != nil {
		openers[model.CurseForge] = p
	}
	if other != nil {
		openers[model.Modrinth] = fallbackOpener{primary: openers[model.Modrinth], others: openers, fallback: other}
		openers[model.CurseForge] = fallbackOpener{primary: openers[model.CurseForge], others: openers, fallback: other}
	}
	return fetch.New(fetch.Options{
		CacheDir: d.cacheDir, Concurrency: d.Config.Concurrency, PackDir: packDir, ManualDir: manual,
		Openers: openers,
	})
}

// fallbackOpener tries the other platform's file when one platform is down or
// does not give the file to this user.
type fallbackOpener struct {
	primary  fetch.Opener
	others   map[model.Source]fetch.Opener
	fallback *fallback
}

// Prepare implements fetch.Preparer for a primary that does.
func (o fallbackOpener) Prepare(ctx context.Context, files []model.FileRef) {
	if p, ok := o.primary.(fetch.Preparer); ok {
		p.Prepare(ctx, files)
	}
}

func (o fallbackOpener) Open(ctx context.Context, f model.FileRef) (io.ReadCloser, error) {
	body, err := o.primary.Open(ctx, f)
	reason := fallbackReason(err)
	if err == nil || reason == "" {
		return body, err
	}
	other, ok := o.fallback.others[f.Hashes.SHA512]
	if !ok || other.ref.Source == f.Source {
		return nil, err
	}
	// The map still holds the fallback openers; go to the platform itself.
	next := o.others[other.ref.Source]
	if wrapped, ok := next.(fallbackOpener); ok {
		next = wrapped.primary
	}
	body, otherErr := next.Open(ctx, other.ref)
	if otherErr != nil {
		return nil, err
	}
	o.fallback.mu.Lock()
	defer o.fallback.mu.Unlock()
	o.fallback.used[reason] = append(o.fallback.used[reason], other.key)
	return body, nil
}

type urlOpener struct{ client *httpx.Client }

func (o urlOpener) Open(ctx context.Context, f model.FileRef) (io.ReadCloser, error) {
	return o.client.Stream(ctx, httpx.Request{URL: f.URL})
}
