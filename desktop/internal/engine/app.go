// Package engine provides the data access used by the desktop UI.
package engine

import (
	"context"
	"os"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/secrets"
	"github.com/rigerc/packdex/internal/userconfig"
)

// App reads and acts on pack data through internal/app. Each call uses a
// fresh Deps from the shared session, as app intends.
type App struct {
	session *app.Session
	cfg     userconfig.Config
	cfgPath string
	secrets secrets.Store
}

// NewApp returns an Engine backed by internal/app. version is reported to the
// session; config is the user config used for operations.
func NewApp(version string, cfg userconfig.Config) *App {
	return &App{
		session: app.NewSession(version, "", app.Endpoints{}),
		cfg:     cfg,
		secrets: secrets.None{},
	}
}

// NewDefault returns an Engine with the user's default config. It makes no
// network calls.
func NewDefault(version string) *App {
	path, err := userconfig.Path()
	if err != nil {
		a := NewApp(version, userconfig.Config{})
		a.secrets = secrets.System()
		return a
	}
	cfg, err := userconfig.Load(path, os.Getenv)
	if err != nil {
		cfg = userconfig.Config{}
	}
	return &App{
		session: app.NewSession(version, path, app.Endpoints{}),
		cfg:     cfg,
		cfgPath: path,
		secrets: secrets.System(),
	}
}

// deps is for reading packs, which needs neither credentials nor a config.toml
// that is valid.
func (a *App) deps() (*app.Deps, error) {
	cfg, err := a.config()
	if err != nil {
		cfg = a.cfg
	}
	return a.depsWith(cfg)
}

// strictDeps is for what depends on the user's settings.
func (a *App) strictDeps() (*app.Deps, error) {
	cfg, err := a.config()
	if err != nil {
		return nil, err
	}
	return a.depsWith(cfg)
}

func (a *App) depsWith(cfg userconfig.Config) (*app.Deps, error) {
	d, err := a.session.Deps(cfg)
	if err != nil {
		return nil, err
	}
	d.Secrets = a.secrets
	return d, nil
}

func (a *App) config() (userconfig.Config, error) {
	if a.cfgPath == "" {
		return a.cfg, nil
	}
	return userconfig.Load(a.cfgPath, os.Getenv)
}

// configWithCredentials is the config with what the environment and the keyring
// have, as for the command line. A locked keyring can ask the user, so it is
// read only for what may go to a platform.
func (a *App) configWithCredentials(ctx context.Context) (userconfig.Config, []model.Warning, error) {
	cfg, err := a.config()
	if err != nil {
		return cfg, nil, err
	}
	warnings := app.LoadCredentials(ctx, &cfg, a.secrets)
	return cfg, warnings, nil
}

// Overview returns local pack overview data.
func (a *App) Overview(dir string) (app.OverviewResult, error) {
	d, err := a.deps()
	if err != nil {
		return app.OverviewResult{}, err
	}
	return d.Overview(dir)
}

// List returns the pack content list.
func (a *App) List(req app.ListRequest) (app.ListResult, []model.Warning, error) {
	d, err := a.deps()
	if err != nil {
		return app.ListResult{}, nil, err
	}
	return d.List(req)
}

// Why explains why a key is present.
func (a *App) Why(dir, key string) (app.WhyResult, []model.Warning, error) {
	d, err := a.deps()
	if err != nil {
		return app.WhyResult{}, nil, err
	}
	return d.Why(context.Background(), dir, key)
}

// online is the Deps for what asks a platform: the user's settings with the
// credentials the command line would use.
func (a *App) online(ctx context.Context) (*app.Deps, []model.Warning, error) {
	cfg, warnings, err := a.configWithCredentials(ctx)
	if err != nil {
		return nil, warnings, err
	}
	d, err := a.depsWith(cfg)
	return d, warnings, err
}

// Search looks projects up for the pack in dir.
func (a *App) Search(ctx context.Context, dir string, o app.SearchOptions) (app.SearchResult, error) {
	d, _, err := a.online(ctx)
	if err != nil {
		return app.SearchResult{}, err
	}
	return d.Search(ctx, dir, o)
}

// Info describes a project.
func (a *App) Info(ctx context.Context, dir, ref string) (app.InfoResult, error) {
	d, _, err := a.online(ctx)
	if err != nil {
		return app.InfoResult{}, err
	}
	return d.Info(ctx, dir, ref)
}

// Add puts projects into the pack, or with DryRun says what it would do.
func (a *App) Add(ctx context.Context, dir string, o app.AddOptions) (app.AddResult, []model.Warning, error) {
	d, warnings, err := a.online(ctx)
	if err != nil {
		return app.AddResult{}, warnings, err
	}
	res, more, err := d.Add(ctx, dir, o)
	return res, append(warnings, more...), err
}

// Remove takes entries out of the pack.
func (a *App) Remove(ctx context.Context, dir string, keys []string) (app.RemoveResult, []model.Warning, error) {
	d, warnings, err := a.online(ctx)
	if err != nil {
		return app.RemoveResult{}, warnings, err
	}
	res, more, err := d.Remove(ctx, dir, keys)
	return res, append(warnings, more...), err
}

// Update moves entries to their newest versions, or with check says what it
// would do. Finding updates is not an error here: the result holds them.
func (a *App) Update(ctx context.Context, dir string, keys []string, check, force bool) (app.UpdateResult, []model.Warning, error) {
	d, warnings, err := a.online(ctx)
	if err != nil {
		return app.UpdateResult{}, warnings, err
	}
	res, more, err := d.Update(ctx, dir, keys, check, force)
	return normalizeCheckResult(res, append(warnings, more...), err)
}

// UpdateVersions moves the pack to other Minecraft and loader versions, or with
// Check says what that would do.
func (a *App) UpdateVersions(ctx context.Context, q app.VersionsRequest) (app.VersionsResult, []model.Warning, error) {
	d, warnings, err := a.online(ctx)
	if err != nil {
		return app.VersionsResult{}, warnings, err
	}
	res, more, err := d.UpdateVersions(ctx, q)
	warnings = append(warnings, more...)
	if q.Check {
		return normalizeCheckResult(res, warnings, err)
	}
	return res, warnings, err
}

func normalizeCheckResult[T any](result T, warnings []model.Warning, err error) (T, []model.Warning, error) {
	if model.CodeOf(err) == model.CodeUpdatesFound {
		err = nil
	}
	return result, warnings, err
}

// MinecraftVersions lists the releases of Minecraft, newest first.
func (a *App) MinecraftVersions(ctx context.Context) ([]string, error) {
	d, _, err := a.online(ctx)
	if err != nil {
		return nil, err
	}
	return d.MinecraftVersions(ctx)
}

// LoaderVersions lists the releases of a loader for a Minecraft version.
func (a *App) LoaderVersions(ctx context.Context, loader, minecraft string) ([]string, error) {
	d, _, err := a.online(ctx)
	if err != nil {
		return nil, err
	}
	return d.LoaderVersions(ctx, loader, minecraft)
}

// Pin holds an entry at a version, or lets it go.
func (a *App) Pin(ctx context.Context, dir, key, version string, remove bool) (app.PinResult, []model.Warning, error) {
	d, warnings, err := a.online(ctx)
	if err != nil {
		return app.PinResult{}, warnings, err
	}
	res, more, err := d.Pin(ctx, dir, key, version, remove)
	return res, append(warnings, more...), err
}

// Pair looks for the counterpart of an entry on the other platform.
func (a *App) Pair(ctx context.Context, dir, key, fileID string) (app.PairResult, []model.Warning, error) {
	d, warnings, err := a.online(ctx)
	if err != nil {
		return app.PairResult{}, warnings, err
	}
	res, more, err := d.Pair(ctx, dir, key, fileID)
	return res, append(warnings, more...), err
}

// EditEntry changes the side, optional or channel of an entry.
func (a *App) EditEntry(ctx context.Context, q app.EditEntryRequest) (app.EditEntryResult, []model.Warning, error) {
	d, warnings, err := a.online(ctx)
	if err != nil {
		return app.EditEntryResult{}, warnings, err
	}
	res, more, err := d.EditEntry(ctx, q)
	return res, append(warnings, more...), err
}

// EditPack changes the name, version and summary of a pack. It needs no network.
func (a *App) EditPack(q app.EditPackRequest) (app.EditPackResult, error) {
	d, err := a.deps()
	if err != nil {
		return app.EditPackResult{}, err
	}
	return d.EditPack(q)
}

// Install applies the lock to the pack's game folder.
func (a *App) Install(ctx context.Context, dir string, o app.InstallRequest) (app.InstallResult, []model.Warning, error) {
	o.WorkDir = dir
	d, warnings, err := a.online(ctx)
	if err != nil {
		return app.InstallResult{}, warnings, err
	}
	res, more, err := d.Install(ctx, o)
	return res, append(warnings, more...), err
}

// Play installs/prepares or starts the game through internal/app.
func (a *App) Play(ctx context.Context, req app.PlayRequest) (app.PlayResult, []model.Warning, error) {
	cfg, warnings, err := a.configWithCredentials(ctx)
	if err != nil {
		return app.PlayResult{}, warnings, err
	}
	d, err := a.depsWith(cfg)
	if err != nil {
		return app.PlayResult{}, warnings, err
	}
	res, more, err := d.Play(ctx, req)
	return res, append(warnings, more...), err
}

// GameStatus reports the current game status for a pack.
func (a *App) GameStatus(dir string) (app.GameStatusResult, error) {
	d, err := a.deps()
	if err != nil {
		return app.GameStatusResult{}, err
	}
	return d.GameStatus(dir)
}

// StopGame stops a running game for a pack.
func (a *App) StopGame(ctx context.Context, dir string) (bool, error) {
	d, err := a.deps()
	if err != nil {
		return false, err
	}
	return d.StopGame(ctx, dir)
}

// ConfigGet reads one user setting.
func (a *App) ConfigGet(key string) (app.ConfigEntry, error) {
	d, err := a.strictDeps()
	if err != nil {
		return app.ConfigEntry{}, err
	}
	return d.ConfigGet(key)
}

// ConfigSet writes one user setting.
func (a *App) ConfigSet(ctx context.Context, key, value string) (app.ConfigEntry, error) {
	d, err := a.strictDeps()
	if err != nil {
		return app.ConfigEntry{}, err
	}
	return d.ConfigSet(ctx, key, value)
}
