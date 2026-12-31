package catalog

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/platform"
)

// Mode is the value of --catalog.
type Mode string

// Catalog modes.
const (
	ModeAuto   Mode = "auto"
	ModeModDex Mode = "moddex" // fail instead of falling back
	ModeDirect Mode = "direct" // never call the primary
)

// CodeCatalogUnavailable is the warning code of a degraded run.
const CodeCatalogUnavailable model.Code = "catalog_unavailable"

const (
	defaultTimeout = 5 * time.Second
	maxRetryWait   = 10 * time.Second
	// outageLimit consecutive outages make the rest of the run skip the primary.
	outageLimit = 2
)

// AutoOptions configures Auto. The zero value of each field has a default.
type AutoOptions struct {
	Mode    Mode          // default ModeAuto
	Timeout time.Duration // per call to the primary, default 5s
	// Sleep waits out a short Retry-After; injected by tests.
	Sleep func(ctx context.Context, d time.Duration) error
	Now   func() time.Time
	// HasToken is whether the primary is asked with a token, which allows more
	// requests.
	HasToken bool
	// Wait is shared with other Autos that use the same token; nil is one of its
	// own.
	Wait *Wait
}

// Auto uses a primary catalog and falls back to a second one when the primary
// is unavailable or lacks a project. It is safe for concurrent use.
type Auto struct {
	primary  Catalog
	fallback Catalog
	opts     AutoOptions

	mu      sync.Mutex
	outages int
	down    bool
	warning *model.Warning
}

var _ Catalog = (*Auto)(nil)

// NewAuto builds an Auto. primary may be nil in ModeDirect.
func NewAuto(primary, fallback Catalog, opts AutoOptions) *Auto {
	if opts.Mode == "" {
		opts.Mode = ModeAuto
	}
	if opts.Timeout <= 0 {
		opts.Timeout = defaultTimeout
	}
	if opts.Sleep == nil {
		opts.Sleep = sleep
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Wait == nil {
		opts.Wait = &Wait{mu: sync.Mutex{}, until: time.Time{}}
	}
	return &Auto{primary: primary, fallback: fallback, opts: opts, mu: sync.Mutex{}, outages: 0, down: false, warning: nil}
}

// Name returns the mode.
func (a *Auto) Name() string { return string(a.opts.Mode) }

// Degraded reports whether the primary was unavailable for any call.
func (a *Auto) Degraded() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.warning != nil
}

// Warnings returns the single catalog_unavailable warning, if any, followed by
// the warnings of the wrapped catalogs.
func (a *Auto) Warnings() []model.Warning {
	var out []model.Warning
	a.mu.Lock()
	if a.warning != nil {
		out = append(out, *a.warning)
	}
	a.mu.Unlock()
	for _, c := range []Catalog{a.primary, a.fallback} {
		if w, ok := c.(interface{ Warnings() []model.Warning }); ok {
			out = append(out, w.Warnings()...)
		}
	}
	return out
}

// Search implements Catalog.
func (a *Auto) Search(ctx context.Context, q platform.Query) ([]Hit, error) {
	hits, _, err := route(ctx, a, q.Type, func(ctx context.Context, c Catalog) ([]Hit, error) {
		return c.Search(ctx, q)
	})
	return hits, err
}

// Lookup implements Catalog.
func (a *Auto) Lookup(ctx context.Context, ref Ref) (Identity, error) {
	id, _, err := route(ctx, a, ref.Type, func(ctx context.Context, c Catalog) (Identity, error) {
		return c.Lookup(ctx, ref)
	})
	return id, err
}

// Counterparts implements Catalog. An incomplete primary list is replaced only
// by a complete one from the fallback.
func (a *Auto) Counterparts(ctx context.Context, id Identity, on model.Source, f platform.Filter) (Candidates, error) {
	call := func(ctx context.Context, c Catalog) (Candidates, error) {
		return c.Counterparts(ctx, id, on, f)
	}
	found, fromPrimary, err := route(ctx, a, id.Type, call)
	if err != nil || found.Complete || !fromPrimary || a.opts.Mode != ModeAuto {
		return found, err
	}
	if other, otherErr := a.fallback.Counterparts(ctx, id, on, f); otherErr == nil && other.Complete {
		return other, nil
	}
	return found, ctx.Err()
}

// Info implements Catalog.
func (a *Auto) Info(ctx context.Context, id Identity) (Info, error) {
	info, _, err := route(ctx, a, id.Type, func(ctx context.Context, c Catalog) (Info, error) {
		return c.Info(ctx, id)
	})
	return info, err
}

// route runs call on the right catalog and reports whether the primary
// answered.
func route[T any](ctx context.Context, a *Auto, kind model.Type, call func(context.Context, Catalog) (T, error)) (T, bool, error) {
	var zero T
	switch a.opts.Mode {
	case ModeDirect:
		out, err := call(ctx, a.fallback)
		return out, false, err
	case ModeModDex:
		out, err := attempt(ctx, a, call)
		if err != nil && errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			err = &model.Error{Code: model.CodeNetwork, Message: "the catalog did not answer in time", Hint: "retry, or use --catalog auto", Entries: nil, Err: err}
		}
		return out, err == nil, err
	}
	// ModDex lists neither resource packs nor shaders, so asking it says nothing
	// about its health.
	if kind == model.TypeResourcePack || kind == model.TypeShader || a.skipPrimary() {
		out, err := call(ctx, a.fallback)
		return out, false, err
	}
	out, err := attempt(ctx, a, call)
	if ctx.Err() != nil {
		return zero, false, ctx.Err()
	}
	switch classify(err) {
	case verdictAnswer:
		a.recordAnswer()
		return out, err == nil, err
	case verdictMissing:
		a.recordAnswer()
	case verdictLimited:
		a.recordFallback(err, false)
	case verdictOutage:
		a.recordFallback(err, true)
	}
	out, err = call(ctx, a.fallback)
	return out, false, err
}

// attempt calls the primary with the per-call timeout, waiting once for a short
// Retry-After.
func attempt[T any](ctx context.Context, a *Auto, call func(context.Context, Catalog) (T, error)) (T, error) {
	once := func() (T, error) {
		callCtx, cancel := context.WithTimeout(ctx, a.opts.Timeout)
		defer cancel()
		out, err := call(callCtx, a.primary)
		if err != nil && callCtx.Err() != nil && !errors.Is(err, callCtx.Err()) {
			err = errors.Join(err, callCtx.Err())
		}
		return out, err
	}
	out, err := once()
	var service *ServiceError
	if classify(err) != verdictLimited || !errors.As(err, &service) || service.RetryAfter <= 0 || service.RetryAfter > maxRetryWait {
		return out, err
	}
	if waitErr := a.opts.Sleep(ctx, service.RetryAfter); waitErr != nil {
		return out, waitErr
	}
	return once()
}

type verdict int

const (
	verdictAnswer  verdict = iota // the primary works; keep its result or error
	verdictMissing                // it lacks this project
	verdictLimited                // rate limited: fall back, but it is not down
	verdictOutage
)

func classify(err error) verdict {
	if err == nil {
		return verdictAnswer
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return verdictOutage
	}
	var service *ServiceError
	if errors.As(err, &service) {
		return classifyService(service)
	}
	switch model.CodeOf(err) {
	case model.CodeNotFound:
		return verdictMissing
	case model.CodeRateLimited:
		return verdictLimited
	case model.CodeNetwork, model.CodePlatform, model.CodeUnauthorized:
		return verdictOutage
	default:
		return verdictAnswer
	}
}

func classifyService(e *ServiceError) verdict {
	switch e.APICode {
	case serviceAmbiguous, serviceConflict, serviceValidation:
		return verdictAnswer
	case serviceNotFound:
		return verdictMissing
	case serviceRateLimited:
		return verdictLimited
	case serviceUnavailable, serviceRetired:
		return verdictOutage
	}
	switch {
	case e.Status == http.StatusNotFound:
		return verdictMissing
	case e.Status == http.StatusTooManyRequests:
		return verdictLimited
	case e.Status == http.StatusForbidden, e.Status == http.StatusUnauthorized, e.Status >= http.StatusInternalServerError:
		return verdictOutage
	default:
		return verdictAnswer
	}
}

func (a *Auto) skipPrimary() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.down {
		return true
	}
	if !a.opts.Wait.pending(a.opts.Now()) {
		return false
	}
	// The wait may come from another Auto, and this one has to say so too.
	a.warn(a.limitMessage())
	return true
}

// warn keeps the first warning. a.mu must be held.
func (a *Auto) warn(message string) {
	if a.warning == nil {
		a.warning = &model.Warning{Code: CodeCatalogUnavailable, Message: message, Entries: nil}
	}
}

func (a *Auto) limitMessage() string {
	message := "ModDex's request limit is reached, using Modrinth and CurseForge directly. " +
		"Entries may lack their file on the other platform; run packdex pair later to look again"
	if !a.opts.HasToken {
		message += ". A ModDex token (packdex config set moddex_token) raises the limit"
	}
	return message
}

func (a *Auto) recordAnswer() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.outages = 0
}

func (a *Auto) recordFallback(cause error, outage bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if outage {
		a.outages++
		a.down = a.down || a.outages >= outageLimit
	}
	message := "ModDex is unavailable, using Modrinth and CurseForge directly (" + cause.Error() + ")"
	if !outage {
		var service *ServiceError
		if errors.As(cause, &service) && service.RetryAfter > 0 {
			// Asking again before that is refused as well.
			a.opts.Wait.extend(a.opts.Now().Add(service.RetryAfter))
		}
		message = a.limitMessage()
	}
	a.warn(message)
}

func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
