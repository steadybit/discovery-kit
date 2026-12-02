// Copyright 2025 steadybit GmbH. All rights reserved.

package discovery_kit_sdk

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"sync"
	"time"
	"unique"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/steadybit/discovery-kit/go/discovery_kit_api"
	extension_kit "github.com/steadybit/extension-kit"
	"github.com/steadybit/extension-kit/extlogging"
	"github.com/zmwangx/debounce"
)

type discoverFn[T any] func(ctx context.Context) ([]T, error)

type CachedDiscovery[T any] struct {
	Discovery

	mu           sync.RWMutex
	lastModified time.Time
	supplier     discoverFn[T]
	data         []T
	err          error
	lastSuccess  time.Time
	keepDataFor  time.Duration
	retry        *retryOnError
	start        []func()
	// transitions keeps a failing discovery from warning on every refresh: see logOutcome.
	transitions *extlogging.Transitions
}

// transitionKey is the only key a CachedDiscovery tracks: each discovery has its own Transitions.
const transitionKey = "discovery"

type CachedDiscoveryOpt[T any] func(m *CachedDiscovery[T])

type CachedTargetDiscovery struct {
	CachedDiscovery[discovery_kit_api.Target]
}

type CachedDataEnrichmentDiscovery struct {
	CachedDiscovery[discovery_kit_api.EnrichmentData]
}

var (
	ErrDiscoveryTimeout = errors.New("discovery timed out")
)
var (
	_ TargetDiscovery         = (*CachedTargetDiscovery)(nil)
	_ Unwrapper               = (*CachedTargetDiscovery)(nil)
	_ EnrichmentDataDiscovery = (*CachedDataEnrichmentDiscovery)(nil)
	_ Unwrapper               = (*CachedDataEnrichmentDiscovery)(nil)
)

// NewCachedTargetDiscovery returns a caching target discovery.
func NewCachedTargetDiscovery(d TargetDiscovery, opts ...CachedDiscoveryOpt[discovery_kit_api.Target]) *CachedTargetDiscovery {
	c := &CachedTargetDiscovery{
		CachedDiscovery: CachedDiscovery[discovery_kit_api.Target]{
			Discovery: d,
			supplier:  recoverable(internStrings(internTargetStrings, d.DiscoverTargets)),
			data:      make([]discovery_kit_api.Target, 0),
		},
	}
	c.apply(opts)
	return c
}

// apply starts the background refreshes only after all options are applied, so the first refresh
// already uses every option regardless of their order.
func (c *CachedDiscovery[T]) apply(opts []CachedDiscoveryOpt[T]) {
	c.transitions = extlogging.NewTransitions(extlogging.DefaultReminder)
	for _, opt := range opts {
		opt(c)
	}
	for _, start := range c.start {
		start()
	}
	c.start = nil
}

func (c *CachedDiscovery[T]) onStart(fn func()) {
	c.start = append(c.start, fn)
}

func (c *CachedTargetDiscovery) DiscoverTargets(_ context.Context) ([]discovery_kit_api.Target, error) {
	return c.CachedDiscovery.Get()
}

// NewCachedEnrichmentDataDiscovery returns a caching enrichment data discovery.
func NewCachedEnrichmentDataDiscovery(d EnrichmentDataDiscovery, opts ...CachedDiscoveryOpt[discovery_kit_api.EnrichmentData]) *CachedDataEnrichmentDiscovery {
	c := &CachedDataEnrichmentDiscovery{
		CachedDiscovery: CachedDiscovery[discovery_kit_api.EnrichmentData]{
			Discovery: d,
			supplier:  recoverable(internStrings(internEnrichmentDataItemStrings, d.DiscoverEnrichmentData)),
			data:      make([]discovery_kit_api.EnrichmentData, 0),
		},
	}
	c.apply(opts)
	return c
}

func (c *CachedDataEnrichmentDiscovery) DiscoverEnrichmentData(_ context.Context) ([]discovery_kit_api.EnrichmentData, error) {
	return c.CachedDiscovery.Get()
}

func recoverable[T any](fn discoverFn[T]) discoverFn[T] {
	return func(ctx context.Context) (d []T, e error) {
		defer func() {
			if err := recover(); err != nil {
				log.Error().Msgf("discovery panic: %v\n %s", err, string(debug.Stack()))
				// Surface the panic as an error so the cache records a failed discovery
				// instead of a successful empty result (which would publish an empty
				// target/enrichment set and advance the ETag as if it were legitimate).
				e = fmt.Errorf("discovery panicked: %v", err)
			}
		}()
		return fn(ctx)
	}
}

func (c *CachedDiscovery[T]) Get() ([]T, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.data, c.err
}

func (c *CachedDiscovery[T]) LastModified() time.Time {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.lastModified
}

func (c *CachedDiscovery[T]) Unwrap() any {
	return c.Discovery
}

type UpdateFn[U any] func(U) (U, error)

func (c *CachedDiscovery[T]) Update(fn UpdateFn[[]T]) {
	c.update(fn, false)
}

func (c *CachedDiscovery[T]) update(fn UpdateFn[[]T], refresh bool) error {
	started := time.Now()
	log.Trace().Msg("updating discovery")

	c.mu.RLock()
	current := c.data
	c.mu.RUnlock()

	data, err := fn(current)

	c.mu.Lock()
	defer c.mu.Unlock()
	if refresh && err == nil {
		c.lastSuccess = started
	} else if refresh && c.keepDataFor > 0 && !c.lastSuccess.IsZero() && time.Since(c.lastSuccess) <= c.keepDataFor {
		// Unchanged lastModified keeps the ETag stable.
		c.logOutcome(err, started, len(data), "discovery update failed, keeping the last successful result", func(e *zerolog.Event) {
			e.Time("kept_from", c.lastSuccess)
		})
		return err
	}
	c.lastModified = started
	c.data = data
	c.err = err
	c.logOutcome(err, started, len(data), "discovery update failed", nil)
	return err
}

// logOutcome logs an update without repeating a lasting failure on every refresh: the first failure and a changed error
// at WARN, a reminder at WARN every extlogging.DefaultReminder while the same error repeats, the other repeats at DEBUG,
// and the recovery at INFO. A success after a success stays at DEBUG, as before.
func (c *CachedDiscovery[T]) logOutcome(err error, started time.Time, count int, failureMessage string, decorate func(*zerolog.Event)) {
	if c.transitions == nil { // a CachedDiscovery built without NewCached…Discovery; update holds c.mu
		c.transitions = extlogging.NewTransitions(extlogging.DefaultReminder)
	}
	outcome := c.transitions.Observe(transitionKey, err)
	switch outcome.Kind {
	case extlogging.Succeeded:
		log.Debug().TimeDiff("duration", time.Now(), started).Int("count", count).Msg("discovery updated")
		return
	case extlogging.Recovered:
		failingFor := time.Since(outcome.Since).Round(time.Second)
		log.Info().
			Str("discovery", c.Describe().Id).
			Int("count", count).
			Str("failingFor", failingFor.String()).
			Int("failedAttempts", outcome.Attempts).
			Msgf("discovery recovered after %s (%d failed attempts)", failingFor, outcome.Attempts)
		return
	}

	event := updateFailedEvent(log.WithLevel(outcome.Level()), err, started)
	if outcome.Level() != zerolog.DebugLevel {
		// Only for lines that are actually written: Describe is the discovery's own code.
		event.Str("discovery", c.Describe().Id)
	}
	if decorate != nil {
		decorate(event)
	}
	switch outcome.Kind {
	case extlogging.StillFailing:
		event.Time("failingSince", outcome.Since).Int("attempts", outcome.Attempts).
			Msgf("%s (still failing since %s, %d attempts)", failureMessage, outcome.Since.Format(time.RFC3339), outcome.Attempts)
	case extlogging.FailedDifferently:
		event.Time("failingSince", outcome.Since).Int("attempts", outcome.Attempts).Msg(failureMessage + " (now with a different error)")
	default:
		event.Int("attempts", outcome.Attempts).Msg(failureMessage)
	}
}

func updateFailedEvent(event *zerolog.Event, err error, started time.Time) *zerolog.Event {
	event = event.TimeDiff("duration", time.Now(), started)
	extensionError := asExtensionError(err)
	if extensionError == nil {
		return event.Err(err)
	}
	event.Str("title", extensionError.Title)
	if extensionError.Detail != nil {
		event.Str("detail", *extensionError.Detail)
	}
	if extensionError.Instance != nil {
		event.Str("instance", *extensionError.Instance)
	}
	return event
}

// asExtensionError returns the ExtensionError in err's chain, returned as a value or as a pointer, or nil. A typed nil
// *ExtensionError, whose Error() would panic when logged, comes back as one saying so.
func asExtensionError(err error) *extension_kit.ExtensionError {
	var ptr *extension_kit.ExtensionError
	if errors.As(err, &ptr) {
		if ptr == nil {
			return &extension_kit.ExtensionError{Title: "nil *ExtensionError"}
		}
		return ptr
	}
	var val extension_kit.ExtensionError
	if errors.As(err, &val) {
		return &val
	}
	return nil
}

func (c *CachedDiscovery[T]) Refresh(ctx context.Context) {
	err := c.update(func(_ []T) ([]T, error) {
		return c.supplier(ctx)
	}, true)
	if c.retry != nil {
		c.retry.refreshed(err)
	}
}

// WithRefreshTargetsNow triggers a refresh of the cache immediately at creation time.
func WithRefreshTargetsNow() CachedDiscoveryOpt[discovery_kit_api.Target] {
	return WithRefreshNow[discovery_kit_api.Target]()
}

// WithRefreshEnrichmentDataNow triggers a refresh of the cache immediately at creation time.
func WithRefreshEnrichmentDataNow() CachedDiscoveryOpt[discovery_kit_api.EnrichmentData] {
	return WithRefreshNow[discovery_kit_api.EnrichmentData]()
}

// WithRefreshNow triggers a refresh of the cache immediately at creation time.
func WithRefreshNow[T any]() CachedDiscoveryOpt[T] {
	return func(m *CachedDiscovery[T]) {
		m.onStart(func() {
			go m.Refresh(context.Background())
		})
	}
}

// WithRefreshTargetsTrigger triggers a refresh of the cache when an item on the channel is received and will stop when the context is canceled. The refreshes will be throttled by the given throttlePeriod.
func WithRefreshTargetsTrigger(ctx context.Context, ch <-chan struct{}, throttlePeriod time.Duration) CachedDiscoveryOpt[discovery_kit_api.Target] {
	return WithRefreshTrigger[discovery_kit_api.Target](ctx, ch, throttlePeriod)
}

// WithRefreshEnrichmentDataTrigger triggers a refresh of the cache when an item on the channel is received and will stop when the context is canceled. The refreshes will be throttled by the given throttlePeriod.
func WithRefreshEnrichmentDataTrigger(ctx context.Context, ch <-chan struct{}, throttlePeriod time.Duration) CachedDiscoveryOpt[discovery_kit_api.EnrichmentData] {
	return WithRefreshTrigger[discovery_kit_api.EnrichmentData](ctx, ch, throttlePeriod)
}

// WithRefreshTrigger triggers a refresh of the cache when an item on the channel is received and will stop when the context is canceled.
func WithRefreshTrigger[T any](ctx context.Context, ch <-chan struct{}, throttlePeriod time.Duration) CachedDiscoveryOpt[T] {
	return func(m *CachedDiscovery[T]) {
		fn := m.Refresh

		if throttlePeriod > 0 {
			debounced, _ := debounce.ThrottleWithCustomSignature(func(args ...any) any {
				m.Refresh(args[0].(context.Context))
				return nil
			}, throttlePeriod)
			fn = func(ctx context.Context) {
				debounced(ctx)
			}
		}

		m.onStart(func() {
			go func() {
				for {
					select {
					case <-ctx.Done():
						return
					case <-ch:
						fn(ctx)
					}
				}
			}()
		})
	}
}

// WithRefreshTargetsInterval triggers a refresh of the cache at the given interval and will stop when the context is canceled.
func WithRefreshTargetsInterval(ctx context.Context, interval time.Duration) CachedDiscoveryOpt[discovery_kit_api.Target] {
	return WithRefreshInterval[discovery_kit_api.Target](ctx, interval)
}

// WithRefreshEnrichmentDataInterval triggers a refresh of the cache at the given interval and will stop when the context is canceled.
func WithRefreshEnrichmentDataInterval(ctx context.Context, interval time.Duration) CachedDiscoveryOpt[discovery_kit_api.EnrichmentData] {
	return WithRefreshInterval[discovery_kit_api.EnrichmentData](ctx, interval)
}

// WithRefreshInterval triggers a refresh of the cache at the given interval and will stop when the context is canceled.
func WithRefreshInterval[T any](ctx context.Context, interval time.Duration) CachedDiscoveryOpt[T] {
	return func(m *CachedDiscovery[T]) {
		m.onStart(func() {
			go func() {
				for {
					select {
					case <-ctx.Done():
						return
					case <-time.After(interval):
						m.Refresh(ctx)
					}
				}
			}()
		})
	}
}

// WithKeepTargetsOnError keeps serving the last successful targets when a refresh fails, see WithKeepDataOnError.
func WithKeepTargetsOnError(maxAge time.Duration) CachedDiscoveryOpt[discovery_kit_api.Target] {
	return WithKeepDataOnError[discovery_kit_api.Target](maxAge)
}

// WithKeepEnrichmentDataOnError keeps serving the last successful enrichment data when a refresh fails, see WithKeepDataOnError.
func WithKeepEnrichmentDataOnError(maxAge time.Duration) CachedDiscoveryOpt[discovery_kit_api.EnrichmentData] {
	return WithKeepDataOnError[discovery_kit_api.EnrichmentData](maxAge)
}

// WithKeepDataOnError keeps serving the last successful result when a refresh fails, while it is at most maxAge old.
// Past maxAge, or before the first success, the error is served. Failed Update calls are not affected.
func WithKeepDataOnError[T any](maxAge time.Duration) CachedDiscoveryOpt[T] {
	return func(m *CachedDiscovery[T]) {
		m.keepDataFor = maxAge
	}
}

// WithRetryTargetsOnError retries a failed refresh with exponential backoff, see WithRetryOnError.
func WithRetryTargetsOnError(ctx context.Context, minDelay, maxDelay time.Duration) CachedDiscoveryOpt[discovery_kit_api.Target] {
	return WithRetryOnError[discovery_kit_api.Target](ctx, minDelay, maxDelay)
}

// WithRetryEnrichmentDataOnError retries a failed refresh with exponential backoff, see WithRetryOnError.
func WithRetryEnrichmentDataOnError(ctx context.Context, minDelay, maxDelay time.Duration) CachedDiscoveryOpt[discovery_kit_api.EnrichmentData] {
	return WithRetryOnError[discovery_kit_api.EnrichmentData](ctx, minDelay, maxDelay)
}

// WithRetryOnError retries a failed refresh after minDelay, doubling the delay until it would exceed maxDelay
// (pass the refresh interval). A successful refresh resets the backoff. Retries stop when ctx is canceled.
func WithRetryOnError[T any](ctx context.Context, minDelay, maxDelay time.Duration) CachedDiscoveryOpt[T] {
	return func(m *CachedDiscovery[T]) {
		m.retry = &retryOnError{
			minDelay: minDelay,
			maxDelay: maxDelay,
			refresh: func() {
				if ctx.Err() == nil {
					m.Refresh(ctx)
				}
			},
		}
	}
}

type retryOnError struct {
	minDelay time.Duration
	maxDelay time.Duration
	refresh  func()

	mu    sync.Mutex
	delay time.Duration
	timer *time.Timer
}

func (r *retryOnError) refreshed(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if err == nil {
		if r.timer != nil {
			r.timer.Stop()
			r.timer = nil
		}
		r.delay = 0
		return
	}
	if r.timer != nil { // a retry is already pending
		return
	}
	// Past maxDelay the backoff is exhausted and the regular refreshes take over until one succeeds.
	next := max(2*r.delay, r.minDelay)
	if next > r.maxDelay {
		return
	}
	r.delay = next
	r.timer = time.AfterFunc(r.delay, func() {
		r.mu.Lock()
		r.timer = nil
		r.mu.Unlock()
		r.refresh()
	})
}

type UpdateFunc[D, U any] func(data D, update U) (D, error)

// WithTargetsUpdate triggers an updates the cache using the given function when an item on the channel is received and will stop when the context is canceled.
func WithTargetsUpdate[U any](ctx context.Context, ch <-chan U, fn UpdateFunc[[]discovery_kit_api.Target, U]) CachedDiscoveryOpt[discovery_kit_api.Target] {
	return WithUpdate[discovery_kit_api.Target, U](ctx, ch, fn)
}

// WithEnrichmentDataUpdate triggers an updates the cache using the given function when an item on the channel is received and will stop when the context is canceled.
func WithEnrichmentDataUpdate[U any](ctx context.Context, ch <-chan U, fn UpdateFunc[[]discovery_kit_api.EnrichmentData, U]) CachedDiscoveryOpt[discovery_kit_api.EnrichmentData] {
	return WithUpdate[discovery_kit_api.EnrichmentData, U](ctx, ch, fn)
}

func WithUpdate[T, U any](ctx context.Context, ch <-chan U, fn UpdateFunc[[]T, U]) CachedDiscoveryOpt[T] {
	return func(m *CachedDiscovery[T]) {
		m.onStart(func() {
			go func() {
				for {
					select {
					case <-ctx.Done():
						return
					case update := <-ch:
						m.Update(func(data []T) ([]T, error) {
							return fn(data, update)
						})
					}
				}
			}()
		})
	}
}

type result[T any] struct {
	data []T
	err  error
}

// WithTargetsRefreshTimeout decorates the supplier with a timeout.
func WithTargetsRefreshTimeout(timeout time.Duration) CachedDiscoveryOpt[discovery_kit_api.Target] {
	return WithRefreshTimeout[discovery_kit_api.Target](timeout)
}

// WithEnrichmentDataRefreshTimeout decorates the supplier with a timeout.
func WithEnrichmentDataRefreshTimeout(timeout time.Duration) CachedDiscoveryOpt[discovery_kit_api.EnrichmentData] {
	return WithRefreshTimeout[discovery_kit_api.EnrichmentData](timeout)
}

func WithRefreshTimeout[T any](timeout time.Duration) CachedDiscoveryOpt[T] {
	return func(m *CachedDiscovery[T]) {
		supplier := m.supplier

		m.supplier = func(ctx context.Context) ([]T, error) {
			ctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()

			ch := make(chan result[T], 1)
			go func() {
				data, err := supplier(ctx)
				ch <- result[T]{data: data, err: err}
			}()

			select {
			case <-ctx.Done():
				return nil, ErrDiscoveryTimeout
			case r := <-ch:
				return r.data, r.err
			}
		}
	}
}

type makeHandleFunc func(s string) string

func internStrings[T any](fnInternItem func(makeHandleFunc, T) T, fn discoverFn[T]) discoverFn[T] {
	return func(ctx context.Context) ([]T, error) {
		data, err := fn(ctx)
		if err != nil || len(data) == 0 {
			return data, err
		}

		//keep handles until all are processed so gc won't remove them and break the deduplication
		handles := make([]unique.Handle[string], len(data))
		makeHandle := func(s string) string {
			h := unique.Make(s)
			handles = append(handles, h)
			return h.Value()
		}

		newData := make([]T, len(data))
		for i := range data {
			newData[i] = fnInternItem(makeHandle, data[i])
		}
		return newData, err
	}
}

func internEnrichmentDataItemStrings(makeHandle makeHandleFunc, data discovery_kit_api.EnrichmentData) discovery_kit_api.EnrichmentData {
	return discovery_kit_api.EnrichmentData{
		Id:                 makeHandle(data.Id),
		EnrichmentDataType: makeHandle(data.EnrichmentDataType),
		Attributes:         internAttributes(makeHandle, data.Attributes),
	}
}

func internTargetStrings(makeHandle makeHandleFunc, data discovery_kit_api.Target) discovery_kit_api.Target {
	return discovery_kit_api.Target{
		Id:         makeHandle(data.Id),
		Label:      makeHandle(data.Label),
		TargetType: makeHandle(data.TargetType),
		Attributes: internAttributes(makeHandle, data.Attributes),
	}
}

func internAttributes(makeHandle makeHandleFunc, attributes map[string][]string) map[string][]string {
	var newAttributes = make(map[string][]string, len(attributes))
	for key, values := range attributes {
		var newValues = make([]string, len(values))
		for i, value := range values {
			newValues[i] = makeHandle(value)
		}
		newAttributes[makeHandle(key)] = newValues
	}
	return newAttributes
}
