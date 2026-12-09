# Changelog

## 1.6.1

- fix: the error title of a failed discovery is "Discovery failed" in sentence case, see the [wording guide](https://github.com/steadybit/extension-kit/blob/main/docs/wording.md#capitalization).

## 1.6.0

- fix: a cached discovery created with `WithRefreshTargetsNow` / `WithRefreshEnrichmentDataNow` / `WithRefreshNow` no longer reports an empty result while its first refresh is still running. Its discover endpoint answers with the new "not ready" response of the discovery API instead (`503` with the problem type `discovery_kit_api.DiscoveryNotReadyProblemType`, see [Discovery Not Ready](../../docs/discovery-api.md#discovery-not-ready)), so the agent keeps the targets it already has across an extension restart. A failed first refresh serves its own error as before, an `Update` does not end the wait, and a discovery without `WithRefreshNow` still serves its empty cache until its first refresh. The response is logged at debug.
  - `DiscoverTargets` / `DiscoverEnrichmentData` of such a discovery return `ErrDiscoveryNotReady` until the first refresh has finished. Extension tests that call a discovery right after creating it have to poll until it has. `validate.ValidateEndpointReferences` of `discovery_kit_test` 1.3.0 waits for it; older versions fail on the not-ready response, so e2e tests that validate right after the extension started need 1.3.0.
- chore(deps): `discovery_kit_api` 1.7.2 → 1.8.0

## 1.5.3

- fix: data race introduced in 1.5.2 — the refresh goroutines called the discovery's `Describe` to name it in log lines, racing an extension changing the state `Describe` reads (e.g. tests reassigning the config between cases, caught by `-race`). The id is now read once when the cached discovery is created, before any refresh starts.

## 1.5.2

- Requires `extension-kit` v1.13.2 (up from v1.13.1).
- feat: a cached discovery that keeps failing no longer writes a warning on every refresh. It warns on the first failure and when the error changes, repeats the warning every 15 minutes while the same error persists (saying since when and how many attempts), logs the repeats in between at debug, and logs the recovery once at info. Only refreshes count: a successful `Update` (`WithUpdate`) while the source keeps failing is not a recovery. With `WithKeepDataOnError`, the moment the kept result expires and the error starts being served is always a warning. Every line now names the discovery.
- fix: a failed discovery returning a pointer `*ExtensionError` has its title, detail and instance logged. Before, only an `ExtensionError` value was recognised.

## 1.5.1

- Requires `extension-kit` v1.13.1 (up from v1.12.1). Extensions bumping the SDK also get from it: the configurable bind address `STEADYBIT_EXTENSION_BIND_ADDRESS` (1.13.0), the `exttls` package for self-signed third-party services (1.12.2), and the fix for a data race / nil-pointer panic when the HTTP server is stopped while still starting (1.13.1).
- fix: a discovery include/exclude filter may contain an escaped marker (`\{{key}}`, `\[[key]]`), matching the literal text `{{key}}` / `[[key]]` as in the platform — e.g. a Datadog monitor name with Datadog's own template variables. Before, such a filter stopped the extension from starting.
- chore(deps): `golang.org/x/net` 0.58.0 → 0.62.0 (CVE-2026-78661 in `x/net/html`), `go.opentelemetry.io/otel/*` 1.46.0 → 1.47.0, `otelhttp` 0.71.0 → 0.72.0, `klauspost/compress` 1.20.0 → 1.20.5, `golang.org/x/sys` 0.48.0 → 0.50.0, `golang.org/x/text` 0.41.0 → 0.43.0

## 1.5.0

- feat: `WithKeepTargetsOnError` / `WithKeepEnrichmentDataOnError` / `WithKeepDataOnError` keep serving the last successful result for up to `maxAge` when a refresh fails.
- feat: `WithRetryTargetsOnError` / `WithRetryEnrichmentDataOnError` / `WithRetryOnError` retry a failed refresh with exponential backoff.
- fix: background refreshes start only after all options are applied, so the first refresh uses every option regardless of their order (e.g. `WithRefreshTargetsNow` before `WithTargetsRefreshTimeout`).

## 1.4.1

- Requires `extension-kit` v1.11.1 (up from v1.11.0), for the `extquery` package the filter below is built on.
- feat: operators can exclude targets from discovery inside the extension, using the same query language as environments and blast radii. `STEADYBIT_EXTENSION_DISCOVERY_EXCLUDE_QUERY` drops matching targets and `STEADYBIT_EXTENSION_DISCOVERY_INCLUDE_QUERY` keeps only matching ones; both accept a `_FILE` suffix to read the query from a file. A query applies to every discovery of the extension — narrow it to one with `target.type="..."` in the query itself. Filtered targets never leave the extension, so they cost nothing to transfer, ingest or store. A malformed query stops the extension at start up rather than being ignored. See the README.

## 1.4.0

- **Requires Go 1.26.5** (up from 1.25.0) and `extension-kit` v1.11.0 (up from v1.10.4). Extensions must raise their own `go` directive and toolchain to build against this version.
- feat: `Register` and `ClearRegisteredDiscoveries` now call `exthttp.BumpRevision()`, so the extension index ETag reflects the set of registered discoveries, target describers, attribute describers and enrichment rules. The agent's index-response cache invalidates on registration changes without needing a process restart. The Discover endpoint's own ETag is unchanged.
- fix: data race in `CachedDiscovery.Update` — the previous target/enrichment slice was read while building the new one without holding the lock, racing a concurrent `Update` writing it. It surfaced as a `-race` test failure when a discovery registered with both `WithRefreshTargetsNow` and a short `WithRefreshTargetsInterval` ran its two initial refreshes concurrently. The prior slice is now snapshotted under the read lock before the supplier runs (the supplier still runs unlocked, so `Get` stays non-blocking).
- chore(deps): transitive bumps of `klauspost/compress`, `golang.org/x/net`, `golang.org/x/sys` and `golang.org/x/text`

## 1.3.6

- fix: a panicking discovery no longer publishes a successful empty result — the recovered panic is now surfaced as an error, so the cache records a failed discovery (and keeps returning an error) instead of an empty target/enrichment set with an advanced ETag

## 1.3.5

- fix: restore universal application of the discovery group attribute. v1.3.4 moved injection into the cache supplier chain, which skipped discoveries registered without `NewCachedTargetDiscovery` / `NewCachedEnrichmentDataDiscovery` (and any path going through `WithUpdate`). Injection now happens again in the HTTP discovery adapter, but each request builds a fresh copy of every target's attributes before adding `steadybit.group`. The discovery's underlying maps are never mutated, so this is safe under any level of concurrency and works for cached, non-cached, and incrementally-updated discoveries alike.

## 1.3.4

- fix (incomplete; superseded by 1.3.5): concurrent map iteration and map write when STEADYBIT_EXTENSION_DISCOVERY_GROUP is set. Group injection was moved into the cache supplier chain, fixing the crash but silently dropping the attribute for non-cached discoveries.

## 1.3.3

- Support setting "STEADYBIT_EXTENSION_DISCOVERY_GROUP" environment variable to set the "steadybit.group" attribute for all discovered targets and enrichment data records.

## 1.3.2

- Update dependencies

## 1.3.1

- fix: fatal error: concurrent map iteration and map write

## 1.3.0

- Update dependencies (golang 1.24)

## 1.2.2, 1.2.3

- Added a check for duplicate targets in the discovery data

## 1.2.1

- Fix: add missing Target.Label to string interning

## 1.2.0

- Update to go 1.23
- Intern the discovery data strings by default

## 1.1.1

- add http request to context

## 1.1.0

- Update to discovery_kit_api 1.6.0

## 1.0.7

- additional logging for extension errors during discovery updates

## 1.0.6

- code cleanup

## 1.0.5

- fix: caching discovery usage of write lock
- update dependencies

## 1.0.4

- update to discovery_kit_test 1.1.2

## 1.0.3

- add WithRefreshTimeout option for cached discovery

## 1.0.2

- fix target enrichment rule http adapter

## 1.0.1

- add debug logging when refreshing discovery data

## 1.0.0

- Initial release

