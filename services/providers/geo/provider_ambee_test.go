package geo

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func ambeeTestExecutor(t *testing.T, handler http.HandlerFunc) *ambeeExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAmbeeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func ambeeExecute(executor *ambeeExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestAmbeeExecutorGeocodeByPlace(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	lastAPIKey := ""
	executor := ambeeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/geocode/by-place" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		lastAPIKey = r.Header.Get("x-api-key")
		_, _ = io.WriteString(w, `{"locations":[{"lat":25.03,"lng":121.56,"address":{"label":"Taipei"}}]}`)
	})

	out, err := ambeeExecute(executor, "ambee.geocode_by_place", map[string]any{"place": "Taipei"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastAPIKey != "secret" {
		t.Fatalf("x-api-key = %q", lastAPIKey)
	}
	if lastQuery.Get("place") != "Taipei" {
		t.Fatalf("query = %v", lastQuery)
	}
	locations := out.(map[string]any)["locations"].([]any)
	if len(locations) != 1 || locations[0].(map[string]any)["lat"] != 25.03 {
		t.Fatalf("locations = %#v", locations)
	}
}

func TestAmbeeExecutorAirQuality(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := ambeeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest/by-lat-lng":
			lastQuery = r.URL.Query()
			_, _ = io.WriteString(w, `{"message":"ok","stations":[{"AQI":42}]}`)
		case "/forecast/by-lat-lng":
			_, _ = io.WriteString(w, `{"successful":true,"data":{"message":"forecast","data":[{"AQI":7}]}}`)
		case "/history/by-lat-lng":
			lastQuery = r.URL.Query()
			_, _ = io.WriteString(w, `{"message":"history","data":[{"AQI":5}]}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	latest, err := ambeeExecute(executor, "ambee.get_air_quality_by_lat_lng", map[string]any{"lat": 25.03, "lng": 121.56}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute latest: %v", err)
	}
	if lastQuery.Get("lat") != "25.03" || lastQuery.Get("lng") != "121.56" {
		t.Fatalf("query = %v", lastQuery)
	}
	if stations := latest.(map[string]any)["stations"].([]any); len(stations) != 1 {
		t.Fatalf("stations = %#v", stations)
	}

	forecast, err := ambeeExecute(executor, "ambee.get_air_quality_forecast_by_lat_lng", map[string]any{"lat": 1, "lng": 2}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute forecast: %v", err)
	}
	if entries := forecast.(map[string]any)["forecast"].([]any); len(entries) != 1 || forecast.(map[string]any)["message"] != "forecast" {
		t.Fatalf("forecast = %#v", forecast)
	}

	history, err := ambeeExecute(executor, "ambee.get_air_quality_history_by_lat_lng", map[string]any{"lat": 1, "lng": 2, "from": "2026-01-01 00:00:00", "to": "2026-01-02 00:00:00"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute history: %v", err)
	}
	if lastQuery.Get("from") != "2026-01-01 00:00:00" || lastQuery.Get("to") != "2026-01-02 00:00:00" {
		t.Fatalf("history query = %v", lastQuery)
	}
	if entries := history.(map[string]any)["history"].([]any); len(entries) != 1 {
		t.Fatalf("history = %#v", history)
	}
}

func TestAmbeeExecutorReverseGeocode(t *testing.T) {
	t.Parallel()
	executor := ambeeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/geocode/reverse/by-lat-lng" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"message":"ok","data":[{"lat":1,"lng":2}]}`)
	})

	out, err := ambeeExecute(executor, "ambee.reverse_geocode_by_lat_lng", map[string]any{"lat": 1, "lng": 2}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if locations := out.(map[string]any)["locations"].([]any); len(locations) != 1 {
		t.Fatalf("locations = %#v", locations)
	}
}

func TestAmbeeExecutorMissingResults(t *testing.T) {
	t.Parallel()
	executor := ambeeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"message":"no results"}`)
	})

	_, err := ambeeExecute(executor, "ambee.geocode_by_place", map[string]any{"place": "Nowhere"}, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestAmbeeExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := ambeeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	tests := []struct {
		action string
		input  map[string]any
	}{
		{"ambee.geocode_by_place", map[string]any{}},
		{"ambee.geocode_by_place", map[string]any{"place": ""}},
		{"ambee.reverse_geocode_by_lat_lng", map[string]any{"lng": 2}},
		{"ambee.reverse_geocode_by_lat_lng", map[string]any{"lat": "1", "lng": 2}},
		{"ambee.get_air_quality_by_lat_lng", map[string]any{"lat": 1}},
		{"ambee.get_air_quality_forecast_by_lat_lng", map[string]any{}},
		{"ambee.get_air_quality_history_by_lat_lng", map[string]any{"lat": 1, "lng": 2, "to": "x"}},
	}
	for _, test := range tests {
		_, err := ambeeExecute(executor, test.action, test.input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := ambeeExecute(executor, "ambee.unknown", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAmbeeExecutorStatusErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusBadRequest, `{"message":"bad request"}`, "invalid_input"},
		{http.StatusBadRequest, `plain text`, "invalid_input"},
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"message":"invalid key"}`, "provider_error"},
		{http.StatusForbidden, `{"message":"forbidden"}`, "provider_error"},
		{http.StatusInternalServerError, `{"data":{"message":"boom"}}`, "provider_error"},
	}
	for _, test := range tests {
		test := test
		t.Run(http.StatusText(test.status)+test.body, func(t *testing.T) {
			t.Parallel()
			executor := ambeeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := ambeeExecute(executor, "ambee.get_air_quality_by_lat_lng", map[string]any{"lat": 1, "lng": 2}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestAmbeeExecutorInvalidResponses(t *testing.T) {
	t.Parallel()
	for _, body := range []string{`{"message":"x","stations":"nope"}`, `[]`} {
		executor := ambeeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, body)
		})

		_, err := ambeeExecute(executor, "ambee.get_air_quality_by_lat_lng", map[string]any{"lat": 1, "lng": 2}, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "provider_error")
	}
}

func TestAmbeeExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := ambeeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := ambeeExecute(executor, "ambee.geocode_by_place", map[string]any{"place": "Taipei"}, credentials)
		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) || runtimeError.Code != "connection_credential_invalid" || runtimeError.Status != http.StatusUnprocessableEntity {
			t.Fatalf("credentials %q: error = %v, want connection_credential_invalid/422", credentials, err)
		}
	}
}
