package engine

import (
	"context"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"
)

// Engine is the small surface the desktop UI needs from packdex. Normal
// screen loads use the read methods and must not make network calls; task
// actions may do network and disk work.
type Engine interface {
	Overview(dir string) (app.OverviewResult, error)
	List(req app.ListRequest) (app.ListResult, []model.Warning, error)
	Why(dir, key string) (app.WhyResult, []model.Warning, error)

	Play(ctx context.Context, req app.PlayRequest) (app.PlayResult, []model.Warning, error)
	GameStatus(dir string) (app.GameStatusResult, error)
	StopGame(ctx context.Context, dir string) (bool, error)
	ConfigGet(key string) (app.ConfigEntry, error)
	ConfigSet(ctx context.Context, key, value string) (app.ConfigEntry, error)
}
