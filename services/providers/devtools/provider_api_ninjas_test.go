package devtools

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const apiNinjasTestCredentials = `{"apiKey":"test-key"}`

func newAPINinjasTestExecutor(t *testing.T, handler http.HandlerFunc) *apiNinjasExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAPINinjasExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestAPINinjasWeather(t *testing.T) {
	t.Parallel()

	var path, apiKey string
	var query url.Values
	executor := newAPINinjasTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, apiKey, query = r.URL.Path, r.Header.Get("X-Api-Key"), r.URL.Query()
		_, _ = w.Write([]byte(`{"temp":20,"feels_like":19,"min_temp":15,"max_temp":22,"humidity":50,"wind_speed":3,"wind_degrees":180,"sunrise":1,"sunset":2}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "api_ninjas.weather",
		Input:       map[string]any{"lat": float64(40.7), "lon": float64(-74)},
		Credentials: apiNinjasTestCredentials,
	})
	if err != nil {
		t.Fatalf("weather: %v", err)
	}
	if path != "/v1/weather" || apiKey != "test-key" {
		t.Fatalf("request = %q %q", path, apiKey)
	}
	if query.Get("lat") != "40.7" || query.Get("lon") != "-74" {
		t.Fatalf("query = %#v", query)
	}
	metrics := out.(map[string]any)
	if metrics["temp"] != float64(20) || metrics["feelsLike"] != float64(19) || metrics["windDegrees"] != float64(180) {
		t.Fatalf("metrics = %#v", metrics)
	}
}

func TestAPINinjasGeocode(t *testing.T) {
	t.Parallel()

	executor := newAPINinjasTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("city") != "Paris" || r.URL.Query().Get("country") != "FR" {
			t.Errorf("query = %#v", r.URL.Query())
		}
		_, _ = w.Write([]byte(`[{"name":"Paris","latitude":48.85,"longitude":2.35,"country":"FR"}]`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "api_ninjas.geocode",
		Input:       map[string]any{"city": "Paris", "country": "FR"},
		Credentials: apiNinjasTestCredentials,
	})
	if err != nil {
		t.Fatalf("geocode: %v", err)
	}
	results := out.(map[string]any)["results"].([]map[string]any)
	if len(results) != 1 || results[0]["latitude"] != float64(48.85) {
		t.Fatalf("results = %#v", results)
	}
}

func TestAPINinjasInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newAPINinjasTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"api_ninjas.weather", map[string]any{"lat": float64(1)}},
		{"api_ninjas.air_quality", map[string]any{}},
		{"api_ninjas.air_quality", map[string]any{"lat": float64(1), "lon": float64(2), "city": "Paris"}},
		{"api_ninjas.timezone", map[string]any{"timezone": "UTC", "city": "Paris"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    test.action,
			Input:       test.input,
			Credentials: apiNinjasTestCredentials,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestAPINinjasUpstreamError(t *testing.T) {
	t.Parallel()

	executor := newAPINinjasTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"boom"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "api_ninjas.geocode",
		Input:       map[string]any{"city": "Paris"},
		Credentials: apiNinjasTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestAPINinjasCredentialError(t *testing.T) {
	t.Parallel()

	executor := newAPINinjasTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "api_ninjas.geocode",
		Input:    map[string]any{"city": "Paris"},
	})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
}
