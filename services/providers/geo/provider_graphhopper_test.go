package geo

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newGraphHopperTestExecutor(t *testing.T, handler http.HandlerFunc) (*graphhopperExecutor, string) {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGraphHopperExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	return executor, `{"apiKey":"test-key"}`
}

func TestGraphHopperActions(t *testing.T) {
	t.Parallel()
	var gotQuery string
	executor, credentials := newGraphHopperTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		_, _ = w.Write([]byte(`{"hits":[]}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "graphhopper.geocode", Input: map[string]any{"q": "Taipei"}, Credentials: credentials,
	})
	if err != nil || !strings.Contains(gotQuery, "q=Taipei") || !strings.Contains(gotQuery, "key=test-key") {
		t.Fatalf("geocode: query=%q err=%v", gotQuery, err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "graphhopper.calculate_route",
		Input:       map[string]any{"point": []any{"52.5,13.4", "52.6,13.5"}, "algorithm": "round_trip"},
		Credentials: credentials,
	})
	if err != nil || !strings.Contains(gotQuery, "point=52.5%2C13.4") || !strings.Contains(gotQuery, "algorithm=round_trip") {
		t.Fatalf("calculate_route: query=%q err=%v", gotQuery, err)
	}
}

func TestGraphHopperValidationCredentialAndUpstreamError(t *testing.T) {
	t.Parallel()
	executor, credentials := newGraphHopperTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad key test-key"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "graphhopper.geocode", Input: map[string]any{"q": "Taipei"}, Credentials: credentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "test-key") {
		t.Fatalf("message = %q", err.Error())
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "graphhopper.geocode", Input: map[string]any{"reverse": true}, Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "graphhopper.calculate_route", Input: map[string]any{"point": []any{"a"}, "algorithm": "unknown"}, Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	for _, creds := range []string{"", "not json", "{\"apiKey\":\" \"}"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "graphhopper.geocode", Credentials: creds})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "graphhopper.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
