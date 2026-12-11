# Changelog

## 1.9.0

- feat: optional `shortLabel` on `TargetDescription`: the label as shown under its category, e.g. "Deployments" for "Kubernetes deployments" in the category "Kubernetes". The platform shows it in the target type list of the Explorer and falls back to `label`. See [Target Type Description](../../docs/discovery-api.md#target-type-description).

## 1.8.0

- feat: `DiscoveryNotReadyProblemType`, the problem type of the new "not ready" response of the discover endpoint: a discovery that has no result yet answers `503` with a `DiscoveryKitError` of this type instead of an empty result, and the agent keeps the targets it already has. See [Discovery Not Ready](../../docs/discovery-api.md#discovery-not-ready).
- chore(deps): `oapi-codegen/runtime` 1.8.0 → 1.9.1, `getkin/kin-openapi` 0.152.0 → 0.153.0

## 1.7.1

- Update dependencies

## 1.7.0
- Update dependencies (golang 1.24)

## 1.6.0
- Removed `RestrictedTo` from `DiscoveryDescription`

## 1.5.2
- add TargetEnrichmentRule Matcher Regex (available in platform version >= 2.0.0 and agent version >= 2.0.2)

## 1.5.1
- Deprecate: DiscoveryDescription.restrictTo. Not needed anymore.

## 1.5.0
- Target Ids must be unique across target type
- Aligned Http Method constants

## 1.4.2
- Embed the openapi spec into the api package

## 1.4.1
- Breaking: `enrichmentRules` are no longer an attribute of TargetDescription. Instead, they are now a first level entity as part of `DiscoveryList`. As part of the move to an own entity, `TargetEnrichmentRule` needs an `id` and a `version` attribute.
- Discoveries can now return `enrichmentData` besides `targets`

## 1.4.0

- please use 1.4.1 instead

## 1.3.0

- Removed restriction of discoveries to AWS agents.

## 1.2.0

- Support target enrichment rules.

## 1.0.0

 - Empty release just to bump the version number to 1.0.0.

## 0.1.0

 - Initial release