package client

import (
	"errors"
	"github.com/go-resty/resty/v2"
	"github.com/jarcoal/httpmock"
	"github.com/steadybit/discovery-kit/go/discovery_kit_api"
	"github.com/stretchr/testify/assert"
	"testing"
)

func Test_json_validation(t *testing.T) {
	rClient := resty.New().SetBaseURL("http://localhost:8080")
	httpmock.ActivateNonDefault(rClient.GetClient())
	client := NewDiscoveryClient("/", rClient)

	tests := []struct {
		name     string
		response string
		wantErr  bool
	}{
		{
			name:     "missing id",
			response: `{}`,
			wantErr:  true,
		},
		{
			name:     "valid",
			response: `{ "id": "test", "discover": { "path" : "/discover", "method": "GET" } }`,
			wantErr:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			httpmock.RegisterResponder("GET", "http://localhost:8080/test", httpmock.NewStringResponder(200, tt.response))
			_, err := client.DescribeDiscovery(discovery_kit_api.DescribingEndpointReference{Path: "/test"})
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func Test_discover_not_ready(t *testing.T) {
	mock := httpmock.NewMockTransport()
	client := NewDiscoveryClient("/", resty.New().SetBaseURL("http://localhost:8080").SetTransport(mock))
	notReadyType := `"type": "` + discovery_kit_api.DiscoveryNotReadyProblemType + `"`

	tests := []struct {
		name         string
		status       int
		response     string
		wantNotReady bool
		wantErr      bool
	}{
		{
			name:         "not ready",
			status:       503,
			response:     `{` + notReadyType + `, "title": "Discovery not ready", "detail": "the initial discovery has not completed yet"}`,
			wantNotReady: true,
			wantErr:      true,
		},
		{
			name:     "not ready type with an invalid problem",
			status:   503,
			response: `{` + notReadyType + `}`,
			wantErr:  true,
		},
		{
			name:     "503 of another problem",
			status:   503,
			response: `{"title": "Service unavailable"}`,
			wantErr:  true,
		},
		{
			name:     "500",
			status:   500,
			response: `{"title": "boom"}`,
			wantErr:  true,
		},
		{
			name:     "targets",
			status:   200,
			response: `{"targets": []}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mock.RegisterResponder("GET", "http://localhost:8080/discover", httpmock.NewStringResponder(tt.status, tt.response))
			_, err := client.Discover(discovery_kit_api.DescribingEndpointReferenceWithCallInterval{Path: "/discover"})
			assert.Equal(t, tt.wantErr, err != nil, "error: %v", err)
			assert.Equal(t, tt.wantNotReady, errors.Is(err, ErrDiscoveryNotReady), "error: %v", err)
		})
	}
}
