package engine

import (
	"context"
	"fmt"
	"slices"
	"strings"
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

	PlayFn         func(ctx context.Context, req app.PlayRequest) (app.PlayResult, []model.Warning, error)
	PlayCalls      []app.PlayRequest
	GameStatusFn   func(dir string) (app.GameStatusResult, error)
	StatusCalls    []string
	StopGameFn     func(ctx context.Context, dir string) (bool, error)
	StopCalls      []string
	ConfigGetFn    func(key string) (app.ConfigEntry, error)
	ConfigSetFn    func(ctx context.Context, key, value string) (app.ConfigEntry, error)
	ConfigSetCalls []ConfigSetCall

	config map[string]app.ConfigEntry

	// Each of these answers its call when set; the call is recorded either way.
	SearchFn         func(ctx context.Context, dir string, o app.SearchOptions) (app.SearchResult, error)
	InfoFn           func(ctx context.Context, dir, ref string) (app.InfoResult, error)
	AddFn            func(ctx context.Context, dir string, o app.AddOptions) (app.AddResult, []model.Warning, error)
	RemoveFn         func(ctx context.Context, dir string, keys []string) (app.RemoveResult, []model.Warning, error)
	UpdateFn         func(ctx context.Context, dir string, keys []string, check, force bool) (app.UpdateResult, []model.Warning, error)
	UpdateVersionsFn func(ctx context.Context, q app.VersionsRequest) (app.VersionsResult, []model.Warning, error)
	MinecraftFn      func(ctx context.Context) ([]string, error)
	LoaderFn         func(ctx context.Context, loader, minecraft string) ([]string, error)
	PinFn            func(ctx context.Context, dir, key, version string, remove bool) (app.PinResult, []model.Warning, error)
	PairFn           func(ctx context.Context, dir, key, fileID string) (app.PairResult, []model.Warning, error)
	EditEntryFn      func(ctx context.Context, q app.EditEntryRequest) (app.EditEntryResult, []model.Warning, error)
	EditPackFn       func(q app.EditPackRequest) (app.EditPackResult, error)
	InstallFn        func(ctx context.Context, dir string, o app.InstallRequest) (app.InstallResult, []model.Warning, error)

	// Calls lists the calls of the methods above, in order, as "Name dir key…".
	Calls []string
}

// record notes a call. Nothing is held while a Fn runs.
func (f *Fake) record(call string) {
	f.mu.Lock()
	f.Calls = append(f.Calls, call)
	f.mu.Unlock()
}

// CallsOf returns the recorded calls that start with name.
func (f *Fake) CallsOf(name string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.Calls {
		if c == name || strings.HasPrefix(c, name+" ") {
			out = append(out, c)
		}
	}
	return out
}

// Search answers with SearchFn.
func (f *Fake) Search(ctx context.Context, dir string, o app.SearchOptions) (app.SearchResult, error) {
	f.record(fmt.Sprintf("Search %s %q type=%s offset=%d", dir, o.Query, o.Type, o.Offset))
	if f.SearchFn != nil {
		return f.SearchFn(ctx, dir, o)
	}
	return app.SearchResult{}, nil
}

// Info answers with InfoFn.
func (f *Fake) Info(ctx context.Context, dir, ref string) (app.InfoResult, error) {
	f.record("Info " + dir + " " + ref)
	if f.InfoFn != nil {
		return f.InfoFn(ctx, dir, ref)
	}
	return app.InfoResult{}, nil
}

// Add answers with AddFn.
func (f *Fake) Add(ctx context.Context, dir string, o app.AddOptions) (app.AddResult, []model.Warning, error) {
	f.record(fmt.Sprintf("Add %s %s dry=%t", dir, strings.Join(o.Refs, ","), o.DryRun))
	if f.AddFn != nil {
		return f.AddFn(ctx, dir, o)
	}
	return app.AddResult{DryRun: o.DryRun}, nil, nil
}

// Remove answers with RemoveFn.
func (f *Fake) Remove(ctx context.Context, dir string, keys []string) (app.RemoveResult, []model.Warning, error) {
	f.record("Remove " + dir + " " + strings.Join(keys, ","))
	if f.RemoveFn != nil {
		return f.RemoveFn(ctx, dir, keys)
	}
	return app.RemoveResult{}, nil, nil
}

// Update answers with UpdateFn.
func (f *Fake) Update(ctx context.Context, dir string, keys []string, check, force bool) (app.UpdateResult, []model.Warning, error) {
	f.record(fmt.Sprintf("Update %s %s check=%t force=%t", dir, strings.Join(keys, ","), check, force))
	if f.UpdateFn != nil {
		return f.UpdateFn(ctx, dir, keys, check, force)
	}
	return app.UpdateResult{Check: check}, nil, nil
}

// UpdateVersions answers with UpdateVersionsFn.
func (f *Fake) UpdateVersions(ctx context.Context, q app.VersionsRequest) (app.VersionsResult, []model.Warning, error) {
	f.record(fmt.Sprintf("UpdateVersions %s mc=%s loader=%s check=%t drop=%t", q.WorkDir, q.Minecraft, q.LoaderVersion, q.Check, q.DropMissing))
	if f.UpdateVersionsFn != nil {
		return f.UpdateVersionsFn(ctx, q)
	}
	return app.VersionsResult{Check: q.Check}, nil, nil
}

// MinecraftVersions answers with MinecraftFn.
func (f *Fake) MinecraftVersions(ctx context.Context) ([]string, error) {
	f.record("MinecraftVersions")
	if f.MinecraftFn != nil {
		return f.MinecraftFn(ctx)
	}
	return nil, nil
}

// LoaderVersions answers with LoaderFn.
func (f *Fake) LoaderVersions(ctx context.Context, loader, minecraft string) ([]string, error) {
	f.record("LoaderVersions " + loader + " " + minecraft)
	if f.LoaderFn != nil {
		return f.LoaderFn(ctx, loader, minecraft)
	}
	return nil, nil
}

// Pin answers with PinFn.
func (f *Fake) Pin(ctx context.Context, dir, key, version string, remove bool) (app.PinResult, []model.Warning, error) {
	f.record(fmt.Sprintf("Pin %s %s version=%s remove=%t", dir, key, version, remove))
	if f.PinFn != nil {
		return f.PinFn(ctx, dir, key, version, remove)
	}
	return app.PinResult{Key: key}, nil, nil
}

// Pair answers with PairFn.
func (f *Fake) Pair(ctx context.Context, dir, key, fileID string) (app.PairResult, []model.Warning, error) {
	f.record("Pair " + dir + " " + key + " " + fileID)
	if f.PairFn != nil {
		return f.PairFn(ctx, dir, key, fileID)
	}
	return app.PairResult{}, nil, nil
}

// EditEntry answers with EditEntryFn.
func (f *Fake) EditEntry(ctx context.Context, q app.EditEntryRequest) (app.EditEntryResult, []model.Warning, error) {
	var parts []string
	if q.Side != nil {
		parts = append(parts, "side="+string(*q.Side))
	}
	if q.Optional != nil {
		parts = append(parts, fmt.Sprintf("optional=%t", *q.Optional))
	}
	if q.Channel != nil {
		parts = append(parts, "channel="+string(*q.Channel))
	}
	f.record("EditEntry " + q.WorkDir + " " + q.Key + " " + strings.Join(parts, " "))
	if f.EditEntryFn != nil {
		return f.EditEntryFn(ctx, q)
	}
	return app.EditEntryResult{Key: q.Key}, nil, nil
}

// EditPack answers with EditPackFn.
func (f *Fake) EditPack(q app.EditPackRequest) (app.EditPackResult, error) {
	var parts []string
	for name, v := range map[string]*string{"name": q.Name, "version": q.Version, "summary": q.Summary} {
		if v != nil {
			parts = append(parts, name+"="+*v)
		}
	}
	slices.Sort(parts)
	f.record("EditPack " + q.WorkDir + " " + strings.Join(parts, " "))
	if f.EditPackFn != nil {
		return f.EditPackFn(q)
	}
	return app.EditPackResult{}, nil
}

// WhyCall records a Why call.
type WhyCall struct {
	Dir string
	Key string
}

// ConfigSetCall records a ConfigSet call.
type ConfigSetCall struct {
	Key   string
	Value string
}

// NewFake returns an empty Fake engine.
func NewFake() *Fake {
	return &Fake{
		overviews: map[string]app.OverviewResult{},
		lists:     map[string]app.ListResult{},
		whys:      map[string]app.WhyResult{},
		warnings:  map[string][]model.Warning{},
		errs:      map[string]error{},
		config:    map[string]app.ConfigEntry{},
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

// SetConfig sets a config entry returned by ConfigGet.
func (f *Fake) SetConfig(key string, e app.ConfigEntry) {
	f.mu.Lock()
	f.config[key] = e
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

// Install applies the configured install result.
func (f *Fake) Install(ctx context.Context, dir string, o app.InstallRequest) (app.InstallResult, []model.Warning, error) {
	f.record(fmt.Sprintf("Install %s side=%s dry=%v", dir, o.Side, o.DryRun))
	if f.InstallFn != nil {
		return f.InstallFn(ctx, dir, o)
	}
	return app.InstallResult{}, nil, nil
}

// Play returns the configured play result.
func (f *Fake) Play(ctx context.Context, req app.PlayRequest) (app.PlayResult, []model.Warning, error) {
	f.mu.Lock()
	f.PlayCalls = append(f.PlayCalls, req)
	fn := f.PlayFn
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, req)
	}
	return app.PlayResult{}, nil, nil
}

// GameStatus returns the configured game status.
func (f *Fake) GameStatus(dir string) (app.GameStatusResult, error) {
	f.mu.Lock()
	f.StatusCalls = append(f.StatusCalls, dir)
	fn := f.GameStatusFn
	f.mu.Unlock()
	if fn != nil {
		return fn(dir)
	}
	return app.GameStatusResult{Dir: dir, Log: ""}, nil
}

// StopGame returns the configured stop result.
func (f *Fake) StopGame(ctx context.Context, dir string) (bool, error) {
	f.mu.Lock()
	f.StopCalls = append(f.StopCalls, dir)
	fn := f.StopGameFn
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, dir)
	}
	return false, nil
}

// ConfigGet returns a configured config entry.
func (f *Fake) ConfigGet(key string) (app.ConfigEntry, error) {
	f.mu.Lock()
	fn := f.ConfigGetFn
	e, ok := f.config[key]
	f.mu.Unlock()
	if fn != nil {
		return fn(key)
	}
	if ok {
		return e, nil
	}
	return app.ConfigEntry{Key: key}, nil
}

// ConfigSet records and stores a config value.
func (f *Fake) ConfigSet(ctx context.Context, key, value string) (app.ConfigEntry, error) {
	f.mu.Lock()
	f.ConfigSetCalls = append(f.ConfigSetCalls, ConfigSetCall{Key: key, Value: value})
	fn := f.ConfigSetFn
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, key, value)
	}
	e := app.ConfigEntry{Key: key, Value: value}
	f.mu.Lock()
	f.config[key] = e
	f.mu.Unlock()
	return e, nil
}
