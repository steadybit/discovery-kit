# Changelog

## 1.3.0

- feat: `validate.ValidateEndpointReferences` waits for a discover endpoint that answers with the "not ready" response (`503` with the problem type `discovery_kit_api.DiscoveryNotReadyProblemType`, see [Discovery Not Ready](../../docs/discovery-api.md#discovery-not-ready)) and validates its result once it has one. A discovery of `discovery_kit_sdk` 1.6.0 created with `WithRefreshNow` answers so until its first refresh has finished, so a validation right after the extension started no longer fails depending on timing. A discovery still not ready after one minute fails the validation; change the timeout with `validate.WithNotReadyTimeout`.
- feat: the discover calls of the client (`Discover`, `DiscoverTargets`, `DiscoverEnrichmentData`) return an error wrapping `client.ErrDiscoveryNotReady` for that response, so tests can poll until the discovery has a result.
- chore(deps): `discovery_kit_api` 1.7.2 → 1.8.0

## 1.2.1

- Update dependencies

## 1.2.0

- Update dependencies (golang 1.24)

## 1.1.2

- Only join errors if there are any

## 1.1.0

- Update to discovery_kit_api 1.5.0
- Add some convenience methods to describe target types and attributes

## 1.0.2

- Add response validation using the json schema

## 1.0.1

- include discover endpoint in validation

## 1.0.0

- Initial release

