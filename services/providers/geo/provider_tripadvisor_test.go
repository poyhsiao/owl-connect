package geo

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const tripadvisorTestCredentials = `{"apiKey":"ta-secret"}`

func newTripadvisorTestExecutor(t *testing.T, handler http.HandlerFunc) *tripadvisorExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTripadvisorExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTripadvisorActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery map[string]string
		wantKey   string
	}{
		{"tripadvisor.search_locations", map[string]any{"searchQuery": "Paris", "latitude": 48.85, "longitude": 2.35, "radius": 10}, "/location/search", map[string]string{"searchQuery": "Paris", "latLong": "48.85,2.35", "radius": "10"}, "locations"},
		{"tripadvisor.search_nearby_locations", map[string]any{"latitude": 48.85, "longitude": 2.35}, "/location/nearby_search", map[string]string{"latLong": "48.85,2.35"}, "locations"},
		{"tripadvisor.get_location_details", map[string]any{"locationId": "123"}, "/location/123/details", nil, "location"},
		{"tripadvisor.get_location_photos", map[string]any{"locationId": "123", "sources": []any{"Travelers", "Official"}, "limit": 5}, "/location/123/photos", map[string]string{"source": "Travelers,Official", "limit": "5"}, "photos"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTripadvisorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.URL.Query().Get("key"); got != "ta-secret" {
					t.Errorf("key = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query %s = %q, want %q", key, got, want)
					}
				}
				if tc.action == "tripadvisor.get_location_photos" {
					_, _ = w.Write([]byte(`{"data":[{"id":9,"images":{"small":{"url":"https://example.com/a.jpg"}}}],"paging":{"results":1}}`))
					return
				}
				_, _ = w.Write([]byte(`{"data":[{"location_id":"123","name":"Eiffel Tower","address_obj":{"city":"Paris"}}]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: tripadvisorTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any)[tc.wantKey]; !ok {
				t.Fatalf("missing %q in %v", tc.wantKey, out)
			}
		})
	}
}

func TestTripadvisorValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTripadvisorTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"ta-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tripadvisor.search_locations", Credentials: "bad", Input: map[string]any{"searchQuery": "Paris"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tripadvisor.search_locations", Credentials: tripadvisorTestCredentials, Input: map[string]any{"searchQuery": "Paris", "latitude": 48.85}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tripadvisor.search_nearby_locations", Credentials: tripadvisorTestCredentials, Input: map[string]any{"latitude": 48.85, "longitude": 2.35, "radiusUnit": "km"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tripadvisor.get_location_details", Credentials: tripadvisorTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tripadvisor.search_locations", Credentials: tripadvisorTestCredentials, Input: map[string]any{"searchQuery": "Paris"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "ta-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tripadvisor.unknown", Credentials: tripadvisorTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
