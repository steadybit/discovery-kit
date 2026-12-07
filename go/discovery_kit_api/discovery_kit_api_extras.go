package discovery_kit_api

// DiscoveryNotReadyProblemType is the type of the DiscoveryKitError a discover endpoint answers with HTTP 503 when the
// discovery has no result yet, e.g. while its first scan after the extension started is still running. It must not
// answer with an empty result then: that reads as "nothing exists" and removes the targets the discovery reported
// before. The agent keeps them for a not-ready discovery. See docs/discovery-api.md#discovery-not-ready.
const DiscoveryNotReadyProblemType = "https://github.com/steadybit/discovery-kit/blob/main/docs/discovery-api.md#discovery-not-ready"

//go:fix inline
func Ptr[T any](val T) *T {
	return new(val)
}
