package geo

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const solcastTestCredentials = `{"apiKey":"solcast-secret"}`

func newSolcastTestExecutor(t *testing.T, handler http.HandlerFunc) *solcastExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSolcastExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSolcastActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		response string
	}{
		{action: "solcast.get_radiation_and_weather_forecast", input: map[string]any{"latitude": -33.8, "longitude": 151.2, "hours": 24},
			wantPath: "/data/forecast/radiation_and_weather", response: `{"forecasts":[{"ghi":500}]}`},
		{action: "solcast.get_radiation_and_weather_live_estimated_actuals", input: map[string]any{"latitude": -33.8, "longitude": 151.2},
			wantPath: "/data/live/radiation_and_weather", response: `{"estimated_actuals":[{"ghi":400}]}`},
		{action: "solcast.get_radiation_and_weather_historic", input: map[string]any{"latitude": -33.8, "longitude": 151.2,
			"start": "2026-01-01T00:00Z", "duration": "P1D"},
			wantPath: "/data/historic/radiation_and_weather", response: `{"forecasts":[{"ghi":300}]}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSolcastTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.wantPath {
					t.Errorf("path = %s, want %s", r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer solcast-secret" {
					t.Errorf("authorization = %q", got)
				}
				if r.URL.Query().Get("format") != "json" {
					t.Errorf("format = %q", r.URL.Query().Get("format"))
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: solcastTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := result["records"].([]any); !ok {
				t.Fatalf("missing records in %#v", result)
			}
		})
	}
}

func TestSolcastValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSolcastTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errors":["invalid solcast-secret"]}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "solcast.get_radiation_and_weather_forecast", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "solcast.get_radiation_and_weather_forecast", Credentials: solcastTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "solcast.get_radiation_and_weather_historic",
		Credentials: solcastTestCredentials, Input: map[string]any{"latitude": 1, "longitude": 2, "start": "2026-01-01"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "solcast.unknown", Credentials: solcastTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "solcast.get_radiation_and_weather_forecast",
		Credentials: solcastTestCredentials, Input: map[string]any{"latitude": 1, "longitude": 2}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "solcast-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newSolcastTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "solcast.get_radiation_and_weather_forecast",
		Credentials: solcastTestCredentials, Input: map[string]any{"latitude": 1, "longitude": 2}})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
