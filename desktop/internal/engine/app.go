// Package engine provides the read-only data access used by the desktop UI.
package engine

import (
	"context"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/userconfig"
)

// App reads pack data through internal/app. Each call uses a fresh Deps from
// the shared session, as app intends; the reads used here touch only local
// files.
type App struct {
	session *app.Session
	cfg     userconfig.Config
}

// NewApp returns an Engine backed by internal/app. version is reported to the
// session; config is the user config used for local reads.
func NewApp(version string, cfg userconfig.Config) *App {
	return &App{
		session: app.NewSession(version, "", app.Endpoints{}),
		cfg:     cfg,
	}
}

// NewDefault returns an Engine with default config. It makes no network calls.
func NewDefault(version string) *App {
	return NewApp(version, userconfig.Config{})
}

func (a *App) deps() (*app.Deps, error) {
	return a.session.Deps(a.cfg)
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
