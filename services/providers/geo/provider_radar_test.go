package geo

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const radarTestCredentials = `{"apiKey":"radar-secret"}`

func newRadarTestExecutor(t *testing.T, handler http.HandlerFunc) *radarExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRadarExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestRadarActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery map[string]string
	}{
		{
			action:    "radar.forward_geocode",
			input:     map[string]any{"query": "1 Main St", "layers": []any{"address", "place"}, "country": []any{"US", "CA"}, "lang": "en"},
			wantPath:  "/v1/geocode/forward",
			wantQuery: map[string]string{"query": "1 Main St", "layers": "address,place", "country": "US,CA", "lang": "en"},
		},
		{
			action:    "radar.reverse_geocode",
			input:     map[string]any{"latitude": 37.77, "longitude": -122.42, "layers": []any{"place"}},
			wantPath:  "/v1/geocode/reverse",
			wantQuery: map[string]string{"coordinates": "37.77,-122.42", "layers": "place"},
		},
		{
			action:   "radar.ip_geocode",
			wantPath: "/v1/geocode/ip",
		},
		{
			action:    "radar.autocomplete",
			input:     map[string]any{"query": "Main", "latitude": 37.77, "longitude": -122.42, "limit": 5, "countryCode": []any{"US"}},
			wantPath:  "/v1/search/autocomplete",
			wantQuery: map[string]string{"query": "Main", "near": "37.77,-122.42", "limit": "5", "countryCode": "US"},
		},
		{
			action:    "radar.search_places",
			input:     map[string]any{"latitude": 37.77, "longitude": -122.42, "chains": []any{"starbucks"}, "categories": []any{"coffee"}, "radius": 1000, "limit": 10},
			wantPath:  "/v1/search/places",
			wantQuery: map[string]string{"near": "37.77,-122.42", "chains": "starbucks", "categories": "coffee", "radius": "1000", "limit": "10"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newRadarTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "radar-secret" {
					t.Errorf("authorization = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				_, _ = w.Write([]byte(`{"meta":{"code":200},"addresses":[{"latitude":37.77}],"places":[],"ip":"1.2.3.4"}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: radarTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestRadarValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRadarTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"meta":{"message":"radar-secret rejected"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "radar.ip_geocode", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "radar.forward_geocode", Credentials: radarTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "radar.reverse_geocode", Credentials: radarTestCredentials, Input: map[string]any{"latitude": 95, "longitude": 0}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "radar.autocomplete", Credentials: radarTestCredentials, Input: map[string]any{"query": "Main", "layers": []any{"invalid"}}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "radar.search_places", Credentials: radarTestCredentials, Input: map[string]any{"latitude": 1, "longitude": 2}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "radar.ip_geocode", Credentials: radarTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "radar-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "radar.unknown", Credentials: radarTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newRadarTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"meta":{"message":"slow down"}}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "radar.ip_geocode", Credentials: radarTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
