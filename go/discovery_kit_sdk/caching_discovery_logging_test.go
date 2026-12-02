// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Steadybit GmbH

package discovery_kit_sdk

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/steadybit/discovery-kit/go/discovery_kit_api"
	extension_kit "github.com/steadybit/extension-kit"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func captureDiscoveryLog(t *testing.T) func() []map[string]any {
	t.Helper()
	var buf bytes.Buffer
	previousLogger, previousLevel := log.Logger, zerolog.GlobalLevel()
	log.Logger = zerolog.New(&buf)
	zerolog.SetGlobalLevel(zerolog.DebugLevel)
	t.Cleanup(func() {
		log.Logger = previousLogger
		zerolog.SetGlobalLevel(previousLevel)
	})
	return func() []map[string]any {
		var lines []map[string]any
		for _, raw := range bytes.Split(bytes.TrimSpace(buf.Bytes()), []byte("\n")) {
			if len(raw) == 0 {
				continue
			}
			var line map[string]any
			require.NoError(t, json.Unmarshal(raw, &line))
			lines = append(lines, line)
		}
		return lines
	}
}

func atLevel(lines []map[string]any, level string) []map[string]any {
	var out []map[string]any
	for _, l := range lines {
		if l["level"] == level {
			out = append(out, l)
		}
	}
	return out
}

func Test_failing_discovery_warns_once_and_logs_the_recovery(t *testing.T) {
	read := captureDiscoveryLog(t)
	ctx := t.Context()
	discovery := bareTargetDiscovery()
	discovery.On("DiscoverTargets", mock.Anything).Return([]discovery_kit_api.Target(nil), errDiscovery).Times(5)
	discovery.On("DiscoverTargets", mock.Anything).Return([]discovery_kit_api.Target{{Id: "a"}}, nil)
	cached := NewCachedTargetDiscovery(discovery)

	for range 6 {
		cached.Refresh(ctx)
	}

	lines := read()
	warnings := atLevel(lines, "warn")
	require.Len(t, warnings, 1, "one warning for five failures in a row")
	assert.Equal(t, "discovery update failed", warnings[0]["message"])
	assert.Equal(t, "example", warnings[0]["discovery"])
	assert.Equal(t, errDiscovery.Error(), warnings[0]["error"])

	assert.Len(t, atLevel(lines, "debug"), 4, "the four repeats")

	recovered := atLevel(lines, "info")
	require.Len(t, recovered, 1)
	assert.Equal(t, "example", recovered[0]["discovery"])
	assert.EqualValues(t, 5, recovered[0]["failedAttempts"])
	assert.Contains(t, recovered[0]["message"], "discovery recovered after")
}

func Test_successful_updates_do_not_reset_a_failing_refresh_streak(t *testing.T) {
	read := captureDiscoveryLog(t)
	discovery := bareTargetDiscovery()
	discovery.On("DiscoverTargets", mock.Anything).Return([]discovery_kit_api.Target(nil), errDiscovery)
	cached := NewCachedTargetDiscovery(discovery)

	for range 3 {
		cached.Refresh(t.Context())
		cached.Update(func(data []discovery_kit_api.Target) ([]discovery_kit_api.Target, error) {
			return append(data, discovery_kit_api.Target{Id: "from-an-event"}), nil
		})
	}

	lines := read()
	assert.Len(t, atLevel(lines, "warn"), 1, "one warning for the failing refreshes")
	assert.Empty(t, atLevel(lines, "info"), "an update succeeding is not a recovery of the refresh")
}

func Test_kept_result_expiring_is_a_warning(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		read := captureDiscoveryLog(t)
		ctx := t.Context()
		discovery := bareTargetDiscovery()
		discovery.On("DiscoverTargets", mock.Anything).Return([]discovery_kit_api.Target{{Id: "a"}}, nil).Once()
		discovery.On("DiscoverTargets", mock.Anything).Return([]discovery_kit_api.Target(nil), errDiscovery)
		cached := NewCachedTargetDiscovery(discovery, WithKeepTargetsOnError(time.Minute))

		cached.Refresh(ctx)
		cached.Refresh(ctx) // fails, keeps the result
		time.Sleep(2 * time.Minute)
		cached.Refresh(ctx) // fails, the kept result is too old now

		warnings := atLevel(read(), "warn")
		require.Len(t, warnings, 2)
		assert.Equal(t, "discovery update failed, keeping the last successful result", warnings[0]["message"])
		assert.Equal(t, "discovery update failed, the last successful result expired, serving the error", warnings[1]["message"])
		assert.Equal(t, "example", warnings[1]["discovery"])
	})
}

func Test_every_written_line_names_the_discovery(t *testing.T) {
	read := captureDiscoveryLog(t)
	discovery := bareTargetDiscovery()
	discovery.On("DiscoverTargets", mock.Anything).Return([]discovery_kit_api.Target(nil), errDiscovery).Twice()
	discovery.On("DiscoverTargets", mock.Anything).Return([]discovery_kit_api.Target{{Id: "a"}}, nil)
	cached := NewCachedTargetDiscovery(discovery)

	for range 4 {
		cached.Refresh(t.Context())
	}

	for _, line := range read() {
		assert.Equal(t, "example", line["discovery"], "line %q", line["message"])
	}
}

func Test_failing_discovery_with_a_typed_nil_extension_error_does_not_panic(t *testing.T) {
	read := captureDiscoveryLog(t)
	var nilError *extension_kit.ExtensionError
	discovery := bareTargetDiscovery()
	discovery.On("DiscoverTargets", mock.Anything).Return([]discovery_kit_api.Target(nil), nilError)
	cached := NewCachedTargetDiscovery(discovery)

	assert.NotPanics(t, func() { cached.Refresh(t.Context()) })

	warnings := atLevel(read(), "warn")
	require.Len(t, warnings, 1)
	assert.Equal(t, "nil *ExtensionError", warnings[0]["title"])
}

func Test_failing_discovery_logs_the_title_of_an_extension_error_pointer(t *testing.T) {
	read := captureDiscoveryLog(t)
	discovery := bareTargetDiscovery()
	discovery.On("DiscoverTargets", mock.Anything).Return([]discovery_kit_api.Target(nil),
		&extension_kit.ExtensionError{Title: "Access denied", Detail: new("403 from the AWS API")})
	cached := NewCachedTargetDiscovery(discovery)

	cached.Refresh(t.Context())

	warnings := atLevel(read(), "warn")
	require.Len(t, warnings, 1)
	assert.Equal(t, "Access denied", warnings[0]["title"])
	assert.Equal(t, "403 from the AWS API", warnings[0]["detail"])
}

// configReadingDiscovery reads mutable state in Describe, like an extension reading its config for the call interval.
type configReadingDiscovery struct {
	interval *string
	done     chan struct{}
}

func (d *configReadingDiscovery) Describe() discovery_kit_api.DiscoveryDescription {
	return discovery_kit_api.DiscoveryDescription{
		Id:       "config-reading",
		Discover: discovery_kit_api.DescribingEndpointReferenceWithCallInterval{CallInterval: d.interval},
	}
}

func (d *configReadingDiscovery) DescribeTarget() discovery_kit_api.TargetDescription {
	return discovery_kit_api.TargetDescription{Id: "config-reading"}
}

func (d *configReadingDiscovery) DiscoverTargets(_ context.Context) ([]discovery_kit_api.Target, error) {
	defer close(d.done)
	return []discovery_kit_api.Target{{Id: "a"}}, nil
}

// Test_refresh_logging_does_not_call_describe guards against a data race (caught by -race): the refresh goroutine
// logged the discovery id by calling Describe, racing the extension changing the state Describe reads.
func Test_refresh_logging_does_not_call_describe(t *testing.T) {
	read := captureDiscoveryLog(t)
	interval := "30s"
	discovery := &configReadingDiscovery{interval: &interval, done: make(chan struct{})}

	cached := NewCachedTargetDiscovery(discovery, WithRefreshTargetsNow())
	other := "60s"
	discovery.interval = &other // written while the initial refresh runs
	<-discovery.done
	require.Eventually(t, func() bool {
		targets, _ := cached.DiscoverTargets(t.Context())
		return len(targets) == 1
	}, time.Second, time.Millisecond)

	require.Eventually(t, func() bool { return len(atLevel(read(), "debug")) == 1 }, time.Second, time.Millisecond)
	assert.Equal(t, "config-reading", atLevel(read(), "debug")[0]["discovery"])
}
