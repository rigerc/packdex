package app

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/rigerc/packdex/internal/catalog"
	"github.com/rigerc/packdex/internal/catalog/direct"
	"github.com/rigerc/packdex/internal/catalog/moddex"
	"github.com/rigerc/packdex/internal/httpx"
	"github.com/rigerc/packdex/internal/java"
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

// Session is what the operations of one process share: the request limits of the
// platforms and their refusals for asking too often. Remembered answers are not
// shared, so each operation sees new versions. It is safe for concurrent use.
type Session struct {
	version    string
	configPath string
	endpoints  Endpoints
	now        func() time.Time

	modrinthLimit   *httpx.Limiter
	curseforgeLimit *httpx.Limiter

	mu sync.Mutex
	// A refusal holds for the key or token it was given for, so these are by the
	// hash of that.
	blocks map[[sha256.Size]byte]*curseforge.Block
	waits  map[[sha256.Size]byte]*catalog.Wait
}

// NewSession builds a Session. The arguments are those of NewDeps.
func NewSession(version, configPath string, ep Endpoints) *Session {
	return &Session{
		version: version, configPath: configPath, endpoints: ep, now: time.Now,
		modrinthLimit: httpx.NewLimiter(modrinthPerMinute), curseforgeLimit: httpx.NewLimiter(curseforgePerMinute),
		mu: sync.Mutex{}, blocks: map[[sha256.Size]byte]*curseforge.Block{}, waits: map[[sha256.Size]byte]*catalog.Wait{},
	}
}

// Deps wires new clients with the settings of cfg, for one operation.
func (s *Session) Deps(cfg userconfig.Config) (*Deps, error) {
	cache := cfg.CacheDir
	if cache == "" {
		dir, err := os.UserCacheDir()
		if err != nil {
			return nil, &model.Error{Code: model.CodeInternal, Message: "cannot find the user cache folder", Hint: "Set cache_dir with packdex config set", Entries: nil, Err: err}
		}
		cache = filepath.Join(dir, "packdex")
	}
	ep := s.endpoints
	agent := "packdex/" + s.version
	options := func(name string, retries int) httpx.Options {
		dir := ""
		if name != "" {
			dir = filepath.Join(cache, "http", name)
		}
		return httpx.Options{UserAgent: agent, Timeout: 0, Retries: retries, MaxRetryAfter: 0, PerMinute: 0, Limiter: nil, ResetHeader: "", CacheDir: dir, Transport: ep.Transport, Sleep: nil, Now: nil}
	}
	client := func(name string, retries int) *httpx.Client { return httpx.New(options(name, retries)) }

	limited := options("modrinth", 0)
	limited.Limiter, limited.ResetHeader = s.modrinthLimit, "X-Ratelimit-Reset"
	mrClient := httpx.New(limited)
	mr := modrinth.New(mrClient, ep.Modrinth, cfg.Credentials.ModrinthToken)
	slow := options("curseforge", 0)
	slow.Limiter = s.curseforgeLimit
	cf := curseforge.New(httpx.New(slow), ep.CurseForge, cfg.Credentials.CurseForgeAPIKey)
	cf.ShareBlock(s.block(cfg.Credentials.CurseForgeAPIKey))
	platforms := map[model.Source]platform.Platform{model.Modrinth: mr}
	if cfg.Credentials.CurseForgeAPIKey != "" {
		platforms[model.CurseForge] = cf
	}

	// Auto owns waiting and falling back, so this client must not retry.
	md := moddex.New(client("moddex", -1), ep.ModDex, cfg.Credentials.ModDexToken)
	md.Version = s.version
	auto := catalog.NewAuto(md, direct.New(platforms, []model.Source{model.Modrinth, model.CurseForge}),
		catalog.AutoOptions{Mode: catalog.Mode(cfg.Catalog), Timeout: 0, Sleep: nil, Now: s.now, HasToken: cfg.Credentials.ModDexToken != "", Wait: s.wait(cfg.Credentials.ModDexToken)})

	return &Deps{
		Version: s.version, Config: cfg, ConfigPath: s.configPath, Secrets: secrets.None{}, Platforms: platforms, CurseForge: cf,
		GitHub: github.New(client("github", 0), ep.GitHub, cfg.Credentials.GitHubToken), Catalog: auto,
		Loader: loader.New(client("", 0), loader.Endpoints{NeoForge: ep.NeoForge, Fabric: ep.Fabric, Quilt: ep.Quilt}), Now: time.Now,
		public: modrinth.New(mrClient, ep.Modrinth, ""),
		files:  client("", 0), cacheDir: cache, endpoints: ep, totalMemory: sysmem.Total,
		GameDir: sharedGameDir(runtime.GOOS, os.Getenv, os.UserHomeDir), gameOS: runtime.GOOS, gameArch: runtime.GOARCH,
		findJava: java.FindJava,
	}, nil
}

func (s *Session) block(key string) *curseforge.Block {
	s.mu.Lock()
	defer s.mu.Unlock()
	sum := sha256.Sum256([]byte(key))
	b, ok := s.blocks[sum]
	if !ok {
		b = curseforge.NewBlock(s.now)
		s.blocks[sum] = b
	}
	return b
}

func (s *Session) wait(token string) *catalog.Wait {
	s.mu.Lock()
	defer s.mu.Unlock()
	sum := sha256.Sum256([]byte(token))
	w, ok := s.waits[sum]
	if !ok {
		w = new(catalog.Wait)
		s.waits[sum] = w
	}
	return w
}

// sharedGameDir is where packdex's own launcher keeps the game for all packs. It
// is not the cache: clearing a cache must not end offline play. "" means that no
// such folder can be found.
func sharedGameDir(goos string, getenv func(string) string, home func() (string, error)) string {
	variable, below := "XDG_DATA_HOME", []string{".local", "share"}
	switch goos {
	case "windows":
		variable, below = "LocalAppData", []string{"AppData", "Local"}
	case "darwin":
		variable, below = "", []string{"Library", "Application Support"}
	}
	if base := getenv(variable); variable != "" && filepath.IsAbs(base) {
		return filepath.Join(base, "packdex", "game")
	}
	dir, err := home()
	if err != nil || !filepath.IsAbs(dir) {
		return ""
	}
	return filepath.Join(append(append([]string{dir}, below...), "packdex", "game")...)
}
