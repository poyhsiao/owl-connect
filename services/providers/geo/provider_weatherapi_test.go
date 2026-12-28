package geo

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const weatherapiTestCredentials = `{"apiKey":"weatherapi-secret"}`

func newWeatherapiTestExecutor(t *testing.T, handler http.HandlerFunc) *weatherapiExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWeatherapiExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/v1/"
	return executor
}

func TestWeatherapiActions(t *testing.T) {
	t.Parallel()
	var gotPath, gotQuery string
	executor := newWeatherapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.RawQuery
		switch gotPath {
		case "/v1/search.json":
			_, _ = w.Write([]byte(`[{"id":1,"name":"London","region":"England","country":"UK","lat":51.5,"lon":-0.1,"url":"https://example/london"}]`))
		case "/v1/current.json":
			_, _ = w.Write([]byte(`{"location":{"name":"London"},"current":{"temp_c":12}}`))
		case "/v1/forecast.json":
			_, _ = w.Write([]byte(`{"location":{"name":"London"},"current":{"temp_c":12},"forecast":{"forecastday":[{"date":"2026-01-01"}]}}`))
		case "/v1/astronomy.json":
			_, _ = w.Write([]byte(`{"location":{"name":"London"},"astronomy":{"astro":{"sunrise":"07:00"}}}`))
		case "/v1/timezone.json":
			_, _ = w.Write([]byte(`{"location":{"name":"London","tz_id":"Europe/London","localtime_epoch":100,"localtime":"2026-01-01 12:00"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weatherapi.search_locations", Input: map[string]any{"query": "London"},
		Credentials: weatherapiTestCredentials,
	})
	if err != nil {
		t.Fatalf("search_locations: %v", err)
	}
	results := out.(map[string]any)["results"].([]any)
	if gotPath != "/v1/search.json" || !strings.Contains(gotQuery, "q=London") || !strings.Contains(gotQuery, "key=weatherapi-secret") {
		t.Fatalf("path=%s query=%s", gotPath, gotQuery)
	}
	if results[0].(map[string]any)["name"] != "London" || results[0].(map[string]any)["raw"] == nil {
		t.Fatalf("results=%#v", results)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weatherapi.get_current_weather", Input: map[string]any{"query": "London", "language": "en"},
		Credentials: weatherapiTestCredentials,
	})
	if err != nil || !strings.Contains(gotQuery, "lang=en") || out.(map[string]any)["current"].(map[string]any)["temp_c"] != float64(12) {
		t.Fatalf("get_current_weather: out=%#v err=%v query=%s", out, err, gotQuery)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weatherapi.get_forecast", Input: map[string]any{"query": "London", "days": 3, "date": "2026-01-01"},
		Credentials: weatherapiTestCredentials,
	})
	if err != nil || gotPath != "/v1/forecast.json" || !strings.Contains(gotQuery, "days=3") || !strings.Contains(gotQuery, "dt=2026-01-01") {
		t.Fatalf("get_forecast: out=%#v err=%v query=%s", out, err, gotQuery)
	}
	if len(out.(map[string]any)["forecastDays"].([]any)) != 1 {
		t.Fatalf("forecastDays=%#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weatherapi.get_astronomy", Input: map[string]any{"query": "London", "date": "2026-01-01"},
		Credentials: weatherapiTestCredentials,
	})
	if err != nil || out.(map[string]any)["astronomy"].(map[string]any)["sunrise"] != "07:00" {
		t.Fatalf("get_astronomy: out=%#v err=%v", out, err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weatherapi.get_timezone", Input: map[string]any{"query": "London"},
		Credentials: weatherapiTestCredentials,
	})
	if err != nil || out.(map[string]any)["timezone"].(map[string]any)["tz_id"] != "Europe/London" {
		t.Fatalf("get_timezone: out=%#v err=%v", out, err)
	}
}

func TestWeatherapiValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWeatherapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"invalid key weatherapi-secret"}}`))
	})

	for _, action := range []string{
		"weatherapi.search_locations", "weatherapi.get_current_weather",
		"weatherapi.get_forecast", "weatherapi.get_astronomy", "weatherapi.get_timezone",
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Input: map[string]any{}, Credentials: weatherapiTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weatherapi.get_current_weather", Input: map[string]any{"query": "London"},
		Credentials: weatherapiTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "weatherapi-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "weatherapi.get_timezone", Input: map[string]any{"query": "London"}, Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weatherapi.unknown", Credentials: weatherapiTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
