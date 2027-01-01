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

	// Search and Info ask the platforms. A change goes through one of the
	// methods below, and with DryRun or check first it writes nothing.
	Search(ctx context.Context, dir string, o app.SearchOptions) (app.SearchResult, error)
	Info(ctx context.Context, dir, ref string) (app.InfoResult, error)
	Add(ctx context.Context, dir string, o app.AddOptions) (app.AddResult, []model.Warning, error)
	Remove(ctx context.Context, dir string, keys []string) (app.RemoveResult, []model.Warning, error)
	Update(ctx context.Context, dir string, keys []string, check, force bool) (app.UpdateResult, []model.Warning, error)
	UpdateVersions(ctx context.Context, q app.VersionsRequest) (app.VersionsResult, []model.Warning, error)
	MinecraftVersions(ctx context.Context) ([]string, error)
	LoaderVersions(ctx context.Context, loader, minecraft string) ([]string, error)
	Pin(ctx context.Context, dir, key, version string, remove bool) (app.PinResult, []model.Warning, error)
	Pair(ctx context.Context, dir, key, fileID string) (app.PairResult, []model.Warning, error)
	EditEntry(ctx context.Context, q app.EditEntryRequest) (app.EditEntryResult, []model.Warning, error)
	EditPack(q app.EditPackRequest) (app.EditPackResult, error)
	Install(ctx context.Context, dir string, o app.InstallRequest) (app.InstallResult, []model.Warning, error)

	Play(ctx context.Context, req app.PlayRequest) (app.PlayResult, []model.Warning, error)
	GameStatus(dir string) (app.GameStatusResult, error)
	StopGame(ctx context.Context, dir string) (bool, error)
	ConfigGet(key string) (app.ConfigEntry, error)
	ConfigSet(ctx context.Context, key, value string) (app.ConfigEntry, error)
}

var (
	_ Engine = (*App)(nil)
	_ Engine = (*Fake)(nil)
)
