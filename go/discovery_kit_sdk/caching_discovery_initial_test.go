// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Steadybit GmbH

package discovery_kit_sdk

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/steadybit/discovery-kit/go/discovery_kit_api"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

// blockingTargetDiscovery returns a discovery whose first DiscoverTargets call waits for release to be closed, the
// way a slow cloud API keeps the first refresh after an extension restart running.
func blockingTargetDiscovery(release <-chan struct{}, first []discovery_kit_api.Target, firstErr error) *MockTargetDiscovery {
	discovery := bareTargetDiscovery()
	discovery.On("DiscoverTargets", mock.Anything).Run(func(mock.Arguments) { <-release }).Return(first, firstErr).Once()
	discovery.On("DiscoverTargets", mock.Anything).Return([]discovery_kit_api.Target{{Id: "later"}}, nil)
	return discovery
}

func Test_refresh_now_reports_pending_until_the_first_refresh_finished(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		release := make(chan struct{})
		releaseOnce := sync.OnceFunc(func() { close(release) })
		defer releaseOnce() // a failed assertion must not leave the refresh blocked, or synctest panics
		discovery := blockingTargetDiscovery(release, []discovery_kit_api.Target{{Id: "a"}}, nil)
		cached := NewCachedTargetDiscovery(discovery, WithRefreshTargetsNow())

		synctest.Wait()
		targets, err := cached.DiscoverTargets(ctx)
		require.ErrorIs(t, err, ErrInitialDiscoveryPending)
		assert.Empty(t, targets)

		releaseOnce()
		synctest.Wait()
		targets, err = cached.DiscoverTargets(ctx)
		require.NoError(t, err)
		assert.Equal(t, []discovery_kit_api.Target{{Id: "a", Attributes: map[string][]string{}}}, targets)
	})
}

func Test_refresh_now_serves_an_empty_first_result(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		discovery := bareTargetDiscovery()
		discovery.On("DiscoverTargets", mock.Anything).Return([]discovery_kit_api.Target{}, nil)
		cached := NewCachedTargetDiscovery(discovery, WithRefreshTargetsNow())

		synctest.Wait()
		targets, err := cached.DiscoverTargets(t.Context())
		require.NoError(t, err)
		assert.Empty(t, targets)
	})
}

func Test_refresh_now_serves_the_error_of_a_failed_first_refresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		discovery := bareTargetDiscovery()
		discovery.On("DiscoverTargets", mock.Anything).Return([]discovery_kit_api.Target(nil), errDiscovery)
		cached := NewCachedTargetDiscovery(discovery, WithRefreshTargetsNow())

		synctest.Wait()
		_, err := cached.DiscoverTargets(t.Context())
		require.ErrorIs(t, err, errDiscovery)
		assert.NotErrorIs(t, err, ErrInitialDiscoveryPending)
	})
}

func Test_refresh_now_stays_pending_after_an_update(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		release := make(chan struct{})
		defer close(release)
		discovery := blockingTargetDiscovery(release, []discovery_kit_api.Target{{Id: "a"}}, nil)
		cached := NewCachedTargetDiscovery(discovery, WithRefreshTargetsNow())

		synctest.Wait()
		cached.Update(func(data []discovery_kit_api.Target) ([]discovery_kit_api.Target, error) {
			return append(data, discovery_kit_api.Target{Id: "partial"}), nil
		})

		_, err := cached.DiscoverTargets(ctx)
		require.ErrorIs(t, err, ErrInitialDiscoveryPending)
	})
}

func Test_refresh_now_pending_ends_with_another_refresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		release := make(chan struct{})
		defer close(release)
		discovery := blockingTargetDiscovery(release, []discovery_kit_api.Target{{Id: "a"}}, nil)
		cached := NewCachedTargetDiscovery(discovery,
			WithRefreshTargetsNow(),
			WithRefreshTargetsInterval(ctx, time.Minute),
		)

		time.Sleep(time.Minute)
		synctest.Wait()
		targets, err := cached.DiscoverTargets(ctx)
		require.NoError(t, err)
		assert.Equal(t, "later", targets[0].Id)
	})
}

func Test_without_refresh_now_the_empty_cache_is_served_as_before(t *testing.T) {
	discovery := bareTargetDiscovery()
	cached := NewCachedTargetDiscovery(discovery, WithRefreshTargetsInterval(t.Context(), time.Hour))

	targets, err := cached.DiscoverTargets(t.Context())
	require.NoError(t, err)
	assert.Empty(t, targets)
}

func Test_refresh_now_enrichment_data_reports_pending(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		defer close(release)
		discovery := newMockEnrichmentDataDiscovery()
		discovery.On("DiscoverEnrichmentData", mock.Anything).Unset()
		discovery.On("DiscoverEnrichmentData", mock.Anything).Run(func(mock.Arguments) { <-release }).Return([]discovery_kit_api.EnrichmentData{}, nil)
		cached := NewCachedEnrichmentDataDiscovery(discovery, WithRefreshEnrichmentDataNow())

		synctest.Wait()
		_, err := cached.DiscoverEnrichmentData(t.Context())
		require.ErrorIs(t, err, ErrInitialDiscoveryPending)
	})
}

// Test_discover_endpoint_fails_while_the_initial_refresh_is_pending checks what the agent sees: an error response, not
// a 200 with no targets, which it would apply as "every target is gone".
func Test_discover_endpoint_fails_while_the_initial_refresh_is_pending(t *testing.T) {
	read := captureDiscoveryLog(t)
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		defer close(release)
		discovery := blockingTargetDiscovery(release, []discovery_kit_api.Target{{Id: "a"}}, nil)
		cached := NewCachedTargetDiscovery(discovery, WithRefreshTargetsNow())
		adapter := newDiscoveryHttpAdapter(cached)

		synctest.Wait()
		recorder := httptest.NewRecorder()
		request := httptest.NewRequestWithContext(context.Background(), http.MethodGet, adapter.description.Discover.Path, nil)
		adapter.handleDiscover(recorder, request, nil)

		assert.Equal(t, http.StatusInternalServerError, recorder.Code)
		assert.Equal(t, "application/json", recorder.Header().Get("Content-Type"))
		assert.JSONEq(t, `{"title":"Discovery Failed","detail":"the initial discovery has not completed yet"}`, recorder.Body.String())
		// The normal state after every start: no error line per call, which would page operators on each rollout.
		assert.Empty(t, atLevel(read(), "error"))
		assert.Len(t, atLevel(read(), "debug"), 1)
	})
}

func Test_discover_endpoint_still_logs_real_errors_at_error_level(t *testing.T) {
	read := captureDiscoveryLog(t)
	assert.True(t, onlyInitialDiscoveryPending(errors.Join(ErrInitialDiscoveryPending, ErrInitialDiscoveryPending)))
	assert.True(t, onlyInitialDiscoveryPending(fmt.Errorf("wrapped: %w", ErrInitialDiscoveryPending)))
	assert.False(t, onlyInitialDiscoveryPending(errors.Join(ErrInitialDiscoveryPending, errDiscovery)))
	assert.False(t, onlyInitialDiscoveryPending(errDiscovery))

	discovery := bareTargetDiscovery()
	discovery.On("DiscoverTargets", mock.Anything).Return([]discovery_kit_api.Target(nil), errDiscovery)
	cached := NewCachedTargetDiscovery(discovery)
	cached.Refresh(t.Context())
	adapter := newDiscoveryHttpAdapter(cached)

	recorder := httptest.NewRecorder()
	request := httptest.NewRequestWithContext(context.Background(), http.MethodGet, adapter.description.Discover.Path, nil)
	adapter.handleDiscover(recorder, request, nil)

	assert.Equal(t, http.StatusInternalServerError, recorder.Code)
	assert.Len(t, atLevel(read(), "error"), 1)
}
