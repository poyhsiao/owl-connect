package geo

import (
	"app/services/contract"
	"app/services/providers/providertest"
	"context"
	"io"
	"net/http"
	"testing"
)

func weatherbitTestExecutor(t *testing.T, handler http.HandlerFunc) *weatherbitExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWeatherbitExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestWeatherbitExecutorCurrentWeather(t *testing.T) {
	t.Parallel()
	executor := weatherbitTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2.0/current" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.URL.Query().Get("key") != "secret" || r.URL.Query().Get("city") != "Taipei" || r.URL.Query().Get("include") != "alerts" {
			t.Errorf("query = %#v", r.URL.Query())
		}
		_, _ = io.WriteString(w, `{"count":1,"data":[{"datetime":"2026-12-22:10","temp":20,"timestamp_utc":"2026-12-22T10:00"}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "weatherbit.get_current_weather",
		Input:       map[string]any{"city": "Taipei", "include": []any{"alerts"}},
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result := out.(map[string]any)
	if result["count"] != 1 || len(result["observations"].([]any)) != 1 {
		t.Fatalf("output = %#v", result)
	}
}

func TestWeatherbitExecutorDailyForecast(t *testing.T) {
	t.Parallel()
	executor := weatherbitTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("lat") != "25.03" || r.URL.Query().Get("lon") != "121.56" || r.URL.Query().Get("days") != "3" {
			t.Errorf("query = %#v", r.URL.Query())
		}
		_, _ = io.WriteString(w, `{"city_name":"Taipei","country_code":"TW","lat":25.03,"lon":121.56,"timezone":"Asia/Taipei","data":[{"datetime":"2026-12-22","temp":20}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "weatherbit.get_daily_forecast",
		Input:       map[string]any{"latitude": 25.03, "longitude": 121.56, "days": float64(3)},
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result := out.(map[string]any)
	if result["city_name"] != "Taipei" || result["latitude"] != 25.03 || len(result["forecast"].([]any)) != 1 {
		t.Fatalf("output = %#v", result)
	}
}

func TestWeatherbitExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := weatherbitTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"weatherbit.get_current_weather", map[string]any{}},
		{"weatherbit.get_current_weather", map[string]any{"latitude": 25.03}},
		{"weatherbit.get_current_weather", map[string]any{"latitude": 91, "longitude": 0}},
		{"weatherbit.get_daily_forecast", map[string]any{"city": "Taipei", "days": float64(17)}},
		{"weatherbit.get_hourly_forecast", map[string]any{"city": "Taipei", "hours": float64(0)}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    test.action,
			Input:       test.input,
			Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "weatherbit.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestWeatherbitExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"error":"quota"}`, "rate_limited"},
		{"bad key", http.StatusUnauthorized, `{"error":"bad key"}`, "provider_error"},
		{"server error", http.StatusInternalServerError, `{"message":"boom"}`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := weatherbitTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "weatherbit.get_current_weather",
				Input:       map[string]any{"city": "Taipei"},
				Credentials: `{"apiKey":"secret"}`,
			})
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestWeatherbitExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := weatherbitTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "weatherbit.get_current_weather",
			Input:       map[string]any{"city": "Taipei"},
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
