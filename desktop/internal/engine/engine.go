package engine

import (
	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"
)

// Engine is the small read surface the desktop views need. It does local work
// only; normal screen loads must not make network calls.
type Engine interface {
	Overview(dir string) (app.OverviewResult, error)
	List(req app.ListRequest) (app.ListResult, []model.Warning, error)
	Why(dir, key string) (app.WhyResult, []model.Warning, error)
}
