package geo

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const mapboxCredentials = `{"apiKey":"pk.mapbox-secret"}`

func newMapboxTestExecutor(t *testing.T, handler http.HandlerFunc) *mapboxExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMapboxExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMapboxActions(t *testing.T) {
	t.Parallel()

	var calls []string
	var batchBody []any
	executor := newMapboxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		if r.URL.Path == "/search/geocode/v6/batch" {
			_ = json.NewDecoder(r.Body).Decode(&batchBody)
		}
		_, _ = io.WriteString(w, `{"type":"FeatureCollection","features":[]}`)
	})
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"mapbox.forward_geocode", map[string]any{"q": "Taipei", "bbox": []any{-180.0, -90.0, 180.0, 90.0}, "proximity": []any{121.5, 25.0}}},
		{"mapbox.reverse_geocode", map[string]any{"longitude": 121.5, "latitude": 25.0}},
		{"mapbox.batch_geocode", map[string]any{"queries": []any{
			map[string]any{"mode": "forward", "q": "Taipei"},
			map[string]any{"mode": "reverse", "longitude": 121.5, "latitude": 25.0},
		}}},
		{"mapbox.get_directions", map[string]any{"profile": "driving-traffic", "coordinates": []any{[]any{121.5, 25.0}, []any{120.3, 22.6}}}},
		{"mapbox.get_matrix", map[string]any{"profile": "driving", "coordinates": []any{[]any{121.5, 25.0}, []any{120.3, 22.6}}}},
	}
	for _, tc := range cases {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: mapboxCredentials,
		}); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
	}
	if !strings.Contains(calls[0], "access_token=pk.mapbox-secret") || !strings.Contains(calls[0], "proximity=121.5%2C25") {
		t.Fatalf("forward call = %q", calls[0])
	}
	if calls[3] != "GET /directions/v5/driving-traffic/121.5,25;120.3,22.6?access_token=pk.mapbox-secret" {
		t.Fatalf("directions call = %q", calls[3])
	}
	if len(batchBody) != 2 {
		t.Fatalf("batch body = %#v", batchBody)
	}
}

func TestMapboxValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newMapboxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	})
	for _, request := range []contract.ExecuteRequest{
		{ActionID: "mapbox.forward_geocode", Input: map[string]any{"bbox": []any{1, 2, 3}}},
		{ActionID: "mapbox.forward_geocode", Input: map[string]any{"bbox": []any{10.0, 20.0, 5.0, 30.0}}},
		{ActionID: "mapbox.batch_geocode", Input: map[string]any{"queries": []any{map[string]any{"mode": "invalid"}}}},
		{ActionID: "mapbox.get_directions", Input: map[string]any{"coordinates": []any{}}},
		{ActionID: "mapbox.get_matrix", Input: map[string]any{"profile": "driving", "coordinates": []any{[]any{200.0, 25.0}}}},
	} {
		request.Credentials = mapboxCredentials
		_, err := executor.Execute(context.Background(), request)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mapbox.unknown", Credentials: mapboxCredentials})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mapbox.forward_geocode"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestMapboxUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"bad request", http.StatusBadRequest, `{"message":"Invalid input"}`, "invalid_input", http.StatusUnprocessableEntity},
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"message":"access_token pk.mapbox-secret invalid"}`, "provider_error", http.StatusBadGateway},
		{"server", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newMapboxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "mapbox.forward_geocode", Input: map[string]any{"q": "Taipei"}, Credentials: mapboxCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
			if strings.Contains(err.Error(), "mapbox-secret") || strings.Contains(err.Error(), "pk.mapbox") {
				t.Fatalf("credential leaked in error: %v", err)
			}
		})
	}
}
