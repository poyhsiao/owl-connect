package geo

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const sherpaTestCredentials = `{"apiKey":"sherpa-secret"}`

func sherpaTestInput() map[string]any {
	return map[string]any{
		"passports": []any{"USA"},
		"travelNodes": []any{
			map[string]any{"type": "ORIGIN", "locationCode": "USA", "departure": map[string]any{"date": "2026-12-27"}},
			map[string]any{"type": "DESTINATION", "locationCode": "CAN", "arrival": map[string]any{"date": "2026-12-28"}},
		},
	}
}

func newSherpaTestExecutor(t *testing.T, handler http.HandlerFunc) *sherpaExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSherpaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSherpaActions(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ action, wantPath string }{
		{"sherpa.get_trip_details", "/v3/trips"},
		{"sherpa.get_trip_summary", "/v3/trips/llm"},
	} {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSherpaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want POST %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if tc.action == "sherpa.get_trip_summary" && r.URL.Query().Get("accept") != "json" {
					t.Errorf("query = %v", r.URL.Query())
				}
				if got := r.Header.Get("x-api-key"); got != "sherpa-secret" {
					t.Errorf("x-api-key = %q", got)
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode body: %v", err)
				}
				data, _ := body["data"].(map[string]any)
				if data["type"] != "TRIP" {
					t.Errorf("data.type = %v", data["type"])
				}
				_, _ = w.Write([]byte(`{"data":{"id":"trip-1"}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: sherpaTestCredentials, Input: sherpaTestInput(),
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

func TestSherpaValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSherpaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errors":[{"detail":"sherpa-secret rejected"}]}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sherpa.get_trip_details", Credentials: `bad`, Input: sherpaTestInput()})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sherpa.get_trip_details", Credentials: sherpaTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sherpa.get_trip_details", Credentials: sherpaTestCredentials, Input: map[string]any{"passports": []any{"USA"}, "travelNodes": []any{map[string]any{"type": "ORIGIN"}}}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sherpa.get_trip_details", Credentials: sherpaTestCredentials, Input: sherpaTestInput()})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "sherpa-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sherpa.unknown", Credentials: sherpaTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSherpaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sherpa.get_trip_details", Credentials: sherpaTestCredentials, Input: sherpaTestInput()})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
