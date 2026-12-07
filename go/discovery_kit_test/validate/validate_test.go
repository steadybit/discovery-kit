package validate

import (
	"net/http"
	"testing"
	"time"

	"github.com/go-resty/resty/v2"
	"github.com/jarcoal/httpmock"
	"github.com/steadybit/discovery-kit/go/discovery_kit_api"
	"github.com/steadybit/discovery-kit/go/discovery_kit_test/client"
	"github.com/stretchr/testify/assert"
)

func jsonResponse(status int, body string) *http.Response {
	res := httpmock.NewStringResponse(status, body)
	res.Header.Set("Content-Type", "application/json")
	return res
}

func jsonResponder(status int, body string) httpmock.Responder {
	return httpmock.NewStringResponder(status, body).HeaderSet(map[string][]string{"Content-Type": {"application/json"}})
}

func registerExtension(discoverStatus int, discoverResponse string) (*resty.Client, *httpmock.MockTransport) {
	mock := httpmock.NewMockTransport()
	rClient := resty.New().SetBaseURL("http://localhost:8080").SetTransport(mock)
	mock.RegisterResponder("GET", "http://localhost:8080/",
		jsonResponder(200, `{"discoveries": [{"method": "GET", "path": "/d"}], "targetTypes": [], "targetAttributes": [], "targetEnrichmentRules": []}`))
	mock.RegisterResponder("GET", "http://localhost:8080/d",
		jsonResponder(200, `{"id": "d", "discover": {"method": "GET", "path": "/d/discover"}}`))
	mock.RegisterResponder("GET", "http://localhost:8080/d/discover", jsonResponder(discoverStatus, discoverResponse))
	return rClient, mock
}

func Test_ValidateEndpointReferences(t *testing.T) {
	tests := []struct {
		name     string
		status   int
		response string
		wantErr  bool
	}{
		{name: "targets", status: 200, response: `{"targets": []}`},
		{name: "another 503 fails", status: 503, response: `{"title": "Service unavailable"}`, wantErr: true},
		{name: "an error fails", status: 500, response: `{"title": "boom"}`, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rClient, mock := registerExtension(tt.status, tt.response)
			err := ValidateEndpointReferences("/", rClient)
			assert.Equal(t, 1, mock.GetCallCountInfo()["GET http://localhost:8080/d/discover"], "discover endpoint called once")
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

const notReady = `{"type": "` + discovery_kit_api.DiscoveryNotReadyProblemType + `", "title": "Discovery not ready"}`

func Test_ValidateEndpointReferences_waits_for_a_discovery_that_is_not_ready(t *testing.T) {
	rClient, mock := registerExtension(200, `{}`)
	mock.RegisterResponder("GET", "http://localhost:8080/d/discover", httpmock.ResponderFromMultipleResponses([]*http.Response{
		jsonResponse(503, notReady),
		jsonResponse(503, notReady),
		jsonResponse(200, `{"targets": [{"id": "t", "label": "t", "targetType": "x", "attributes": {}}]}`),
	}))

	err := ValidateEndpointReferences("/", rClient, WithNotReadyInterval(time.Millisecond))

	assert.NoError(t, err)
	assert.Equal(t, 3, mock.GetCallCountInfo()["GET http://localhost:8080/d/discover"])
}

func Test_ValidateEndpointReferences_validates_the_result_after_not_ready(t *testing.T) {
	rClient, mock := registerExtension(200, `{}`)
	mock.RegisterResponder("GET", "http://localhost:8080/d/discover", httpmock.ResponderFromMultipleResponses([]*http.Response{
		jsonResponse(503, notReady),
		jsonResponse(200, `{"targets": [{"id": "t"}]}`),
	}))

	err := ValidateEndpointReferences("/", rClient, WithNotReadyInterval(time.Millisecond))

	assert.ErrorContains(t, err, "DiscoveryData")
}

func Test_ValidateEndpointReferences_fails_a_discovery_that_stays_not_ready(t *testing.T) {
	rClient, _ := registerExtension(503, notReady)

	start := time.Now()
	err := ValidateEndpointReferences("/", rClient, WithNotReadyTimeout(50*time.Millisecond), WithNotReadyInterval(10*time.Millisecond))

	assert.ErrorIs(t, err, client.ErrDiscoveryNotReady)
	assert.ErrorContains(t, err, "WithNotReadyTimeout")
	assert.Less(t, time.Since(start), time.Second)
}

func Test_ValidateEndpointReferences_calls_a_last_time_at_the_deadline(t *testing.T) {
	rClient, mock := registerExtension(200, `{}`)
	mock.RegisterResponder("GET", "http://localhost:8080/d/discover", httpmock.ResponderFromMultipleResponses([]*http.Response{
		jsonResponse(503, notReady),
		jsonResponse(200, `{"targets": []}`),
	}))

	// The interval is longer than the timeout: the second call must still happen, at the deadline.
	err := ValidateEndpointReferences("/", rClient, WithNotReadyTimeout(50*time.Millisecond), WithNotReadyInterval(time.Hour))

	assert.NoError(t, err)
	assert.Equal(t, 2, mock.GetCallCountInfo()["GET http://localhost:8080/d/discover"])
}
