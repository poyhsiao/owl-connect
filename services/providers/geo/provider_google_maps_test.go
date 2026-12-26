package geo

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
	"io"
)

func newGoogleMapsTestExecutor(t *testing.T, handler http.HandlerFunc) (*google_mapsExecutor, string) {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGoogleMapsExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	return executor, `{"apiKey":"test-key"}`
}

func TestGoogleMapsActions(t *testing.T) {
	t.Parallel()
	var gotKey, gotMask, gotBody string
	executor, credentials := newGoogleMapsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotMask = r.Header.Get("x-goog-api-key"), r.Header.Get("x-goog-fieldmask")
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		_, _ = w.Write([]byte(`{"places":[{"id":"p1"}]}`))
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "google_maps.search_places", Input: map[string]any{"textQuery": "coffee"}, Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("search_places: %v", err)
	}
	if gotKey != "test-key" || !strings.HasPrefix(gotMask, "places.id") || gotBody != `{"textQuery":"coffee"}` {
		t.Fatalf("key=%q mask=%q body=%s", gotKey, gotMask, gotBody)
	}
	if out.(map[string]any)["places"].([]any)[0].(map[string]any)["id"] != "p1" {
		t.Fatalf("out = %#v", out)
	}
	var geocodeQuery string
	geocodeExecutor, _ := newGoogleMapsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		geocodeQuery = r.URL.RawQuery
		_, _ = w.Write([]byte(`{"status":"OK"}`))
	})
	_, err = geocodeExecutor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "google_maps.geocode_address", Input: map[string]any{"address": "Taipei"}, Credentials: credentials,
	})
	if err != nil || !strings.Contains(geocodeQuery, "address=Taipei") || !strings.Contains(geocodeQuery, "key=test-key") {
		t.Fatalf("geocode_address: query=%q err=%v", geocodeQuery, err)
	}
}

func TestGoogleMapsValidationCredentialAndUpstreamError(t *testing.T) {
	t.Parallel()
	executor, credentials := newGoogleMapsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"bad key test-key"}}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "google_maps.search_places", Input: map[string]any{"textQuery": "coffee"}, Credentials: credentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "test-key") {
		t.Fatalf("message = %q", err.Error())
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "google_maps.compute_route_matrix", Input: map[string]any{"fieldMask": "duration"}, Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	for _, creds := range []string{"", "not json", "{\"apiKey\":\" \"}"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "google_maps.search_places", Credentials: creds})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "google_maps.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
