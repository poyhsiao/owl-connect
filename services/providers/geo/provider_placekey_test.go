package geo

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const placekeyTestCredentials = `{"apiKey":"placekey-secret"}`

func newPlacekeyTestExecutor(t *testing.T, handler http.HandlerFunc) *placekeyExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPlacekeyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPlacekeyActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		response string
		check    func(t *testing.T, out any)
	}{
		{
			action: "placekey.get_placekey", input: map[string]any{"query_id": "q1", "latitude": 37.7, "longitude": -122.4},
			wantPath: "/v1/placekey", response: `{"query_id":"q1","placekey":"@5vg-7gv-6p9"}`,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["placekey"] != "@5vg-7gv-6p9" {
					t.Fatalf("out = %v", out)
				}
			},
		},
		{
			action: "placekey.get_placekeys_bulk", input: map[string]any{"queries": []any{map[string]any{"query_id": "q1"}}},
			wantPath: "/v1/placekeys", response: `[{"query_id":"q1","placekey":"@5vg-7gv-6p9"}]`,
			check: func(t *testing.T, out any) {
				if len(out.([]any)) != 1 {
					t.Fatalf("out = %v", out)
				}
			},
		},
		{
			action: "placekey.get_placekey_from_address", input: map[string]any{"street_address": "1 Main St"},
			wantPath: "/v1/placekey", response: `{"query_id":"q2","placekey":"@5vg-7gv-6p9"}`,
		},
		{
			action: "placekey.get_geocode_from_address", input: map[string]any{"street_address": "1 Main St"},
			wantPath: "/v1/placekey",
			response: `{"query_id":"q3","placekey":"@5vg-7gv-6p9","geocode":{"location":{"lat":37.7,"lng":-122.4},"location_type":"rooftop"}}`,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["geocode"] == nil {
					t.Fatalf("out = %v", out)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newPlacekeyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != tc.wantPath || r.Header.Get("apikey") != "placekey-secret" {
					t.Errorf("request = %s %s apikey=%q", r.Method, r.URL.Path, r.Header.Get("apikey"))
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: placekeyTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if tc.check != nil {
				tc.check(t, out)
			}
		})
	}
}

func TestPlacekeyErrors(t *testing.T) {
	t.Parallel()
	executor := newPlacekeyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad placekey-secret"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "placekey.get_placekey", Credentials: placekeyTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "placekey-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "placekey.get_placekey"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "placekey.get_placekeys_bulk", Credentials: placekeyTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "placekey.unknown", Credentials: placekeyTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
