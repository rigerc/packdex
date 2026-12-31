package engine

import (
	"sync"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"
)

// Fake is a test engine with canned results.
type Fake struct {
	mu        sync.Mutex
	overviews map[string]app.OverviewResult
	lists     map[string]app.ListResult
	whys      map[string]app.WhyResult
	warnings  map[string][]model.Warning
	errs      map[string]error

	OverviewCalls []string
	ListCalls     []app.ListRequest
	WhyCalls      []WhyCall
}

// WhyCall records a Why call.
type WhyCall struct {
	Dir string
	Key string
}

// NewFake returns an empty Fake engine.
func NewFake() *Fake {
	return &Fake{
		overviews: map[string]app.OverviewResult{},
		lists:     map[string]app.ListResult{},
		whys:      map[string]app.WhyResult{},
		warnings:  map[string][]model.Warning{},
		errs:      map[string]error{},
	}
}

// SetOverview sets the overview result for a directory.
func (f *Fake) SetOverview(dir string, r app.OverviewResult) {
	f.mu.Lock()
	f.overviews[dir] = r
	f.mu.Unlock()
}

// SetList sets the list result for a directory.
func (f *Fake) SetList(dir string, r app.ListResult, warnings []model.Warning) {
	f.mu.Lock()
	f.lists[dir] = r
	f.warnings["list:"+dir] = warnings
	f.mu.Unlock()
}

// SetWhy sets the why result for a directory and key.
func (f *Fake) SetWhy(dir, key string, r app.WhyResult, warnings []model.Warning) {
	f.mu.Lock()
	f.whys[dir+"\x00"+key] = r
	f.warnings["why:"+dir+"\x00"+key] = warnings
	f.mu.Unlock()
}

// SetErr sets an error for a named operation key like "overview:/dir".
func (f *Fake) SetErr(key string, err error) {
	f.mu.Lock()
	f.errs[key] = err
	f.mu.Unlock()
}

// Overview returns the configured overview.
func (f *Fake) Overview(dir string) (app.OverviewResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.OverviewCalls = append(f.OverviewCalls, dir)
	if err := f.errs["overview:"+dir]; err != nil {
		return app.OverviewResult{}, err
	}
	r, ok := f.overviews[dir]
	if !ok {
		return app.OverviewResult{Dir: dir}, nil
	}
	return r, nil
}

// List returns the configured list.
func (f *Fake) List(req app.ListRequest) (app.ListResult, []model.Warning, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ListCalls = append(f.ListCalls, req)
	if err := f.errs["list:"+req.WorkDir]; err != nil {
		return app.ListResult{}, nil, err
	}
	r := f.lists[req.WorkDir]
	w := f.warnings["list:"+req.WorkDir]
	return r, w, nil
}

// Why returns the configured why result.
func (f *Fake) Why(dir, key string) (app.WhyResult, []model.Warning, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.WhyCalls = append(f.WhyCalls, WhyCall{Dir: dir, Key: key})
	k := dir + "\x00" + key
	if err := f.errs["why:"+k]; err != nil {
		return app.WhyResult{}, nil, err
	}
	r, ok := f.whys[k]
	if !ok {
		return app.WhyResult{Key: key, Paths: [][]string{}}, nil, nil
	}
	w := f.warnings["why:"+k]
	return r, w, nil
}
