// Package engine provides the data access used by the desktop UI.
package engine

import (
	"context"
	"os"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/userconfig"
)

// App reads and acts on pack data through internal/app. Each call uses a
// fresh Deps from the shared session, as app intends.
type App struct {
	session *app.Session
	cfg     userconfig.Config
	cfgPath string
}

// NewApp returns an Engine backed by internal/app. version is reported to the
// session; config is the user config used for operations.
func NewApp(version string, cfg userconfig.Config) *App {
	return &App{
		session: app.NewSession(version, "", app.Endpoints{}),
		cfg:     cfg,
	}
}

// NewDefault returns an Engine with the user's default config. It makes no
// network calls.
func NewDefault(version string) *App {
	path, err := userconfig.Path()
	if err != nil {
		return NewApp(version, userconfig.Config{})
	}
	cfg, err := userconfig.Load(path, os.Getenv)
	if err != nil {
		cfg = userconfig.Config{}
	}
	return &App{
		session: app.NewSession(version, path, app.Endpoints{}),
		cfg:     cfg,
		cfgPath: path,
	}
}

func (a *App) deps() (*app.Deps, error) {
	cfg := a.cfg
	if a.cfgPath != "" {
		if loaded, err := userconfig.Load(a.cfgPath, os.Getenv); err == nil {
			cfg = loaded
		}
	}
	return a.session.Deps(cfg)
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

// Play installs/prepares or starts the game through internal/app.
func (a *App) Play(ctx context.Context, req app.PlayRequest) (app.PlayResult, []model.Warning, error) {
	d, err := a.deps()
	if err != nil {
		return app.PlayResult{}, nil, err
	}
	return d.Play(ctx, req)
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
	d, err := a.deps()
	if err != nil {
		return app.ConfigEntry{}, err
	}
	return d.ConfigGet(key)
}

// ConfigSet writes one user setting.
func (a *App) ConfigSet(ctx context.Context, key, value string) (app.ConfigEntry, error) {
	d, err := a.deps()
	if err != nil {
		return app.ConfigEntry{}, err
	}
	return d.ConfigSet(ctx, key, value)
}
