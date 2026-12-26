package geo

import (
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const openweatherAPICredentials = `{"apiKey":"ow-secret"}`

func newOpenweatherAPITestExecutor(t *testing.T, handler http.HandlerFunc) *openweatherAPIExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOpenweatherAPIExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	executor.tileBaseURL = server.URL

	return executor
}

func TestOpenweatherAPIActions(t *testing.T) {
	t.Parallel()

	executor := newOpenweatherAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("appid") != "ow-secret" {
			t.Errorf("missing appid on %s", r.URL.Path)
		}
		switch {
		case r.URL.Path == "/geo/1.0/direct":
			_, _ = io.WriteString(w, `[{"name":"London","lat":51.5,"lon":-0.1,"country":"GB"}]`)
		case r.URL.Path == "/geo/1.0/reverse":
			_, _ = io.WriteString(w, `[{"name":"London","lat":51.5,"lon":-0.1,"country":"GB"}]`)
		case r.URL.Path == "/geo/1.0/zip":
			_, _ = io.WriteString(w, `{"zip":"SW1A","name":"London","lat":51.5,"lon":-0.1,"country":"GB"}`)
		case r.URL.Path == "/data/2.5/weather":
			_, _ = io.WriteString(w, `{"weather":[{"main":"Rain"}]}`)
		case r.URL.Path == "/data/2.5/forecast":
			_, _ = io.WriteString(w, `{"list":[]}`)
		case r.URL.Path == "/data/2.5/find":
			_, _ = io.WriteString(w, `{"list":[]}`)
		case r.URL.Path == "/data/2.5/air_pollution", r.URL.Path == "/data/2.5/air_pollution/forecast", r.URL.Path == "/data/2.5/air_pollution/history":
			_, _ = io.WriteString(w, `{"list":[]}`)
		case r.URL.Path == "/data/3.0/onecall":
			if r.URL.Query().Get("exclude") == "current,minutely,hourly,alerts" {
				_, _ = io.WriteString(w, `{"daily":[{"dt":1700000000,"uvi":3.5}]}`)
			} else {
				_, _ = io.WriteString(w, `{"current":{"dt":1700000000,"uvi":4.2}}`)
			}
		case r.URL.Path == "/data/3.0/onecall/timemachine":
			_, _ = io.WriteString(w, `{"data":[{"dt":1700000000,"uvi":2.1}]}`)
		case strings.HasPrefix(r.URL.Path, "/map/"):
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("PNGDATA"))
		case r.URL.Path == "/data/3.0/stations" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"id":"st1","name":"Station","latitude":1,"longitude":2}`)
		case r.URL.Path == "/data/3.0/stations" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `[{"id":"st1","name":"Station","latitude":1,"longitude":2}]`)
		case r.URL.Path == "/data/3.0/stations/st1" && r.Method == http.MethodPut:
			_, _ = io.WriteString(w, `{"id":"st1","name":"Updated","latitude":1,"longitude":2}`)
		case r.URL.Path == "/data/3.0/stations/st1" && r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/data/3.0/stations/st1" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"id":"st1","name":"Station","latitude":1,"longitude":2}`)
		case r.URL.Path == "/data/3.0/measurements" && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/data/3.0/measurements" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `[{"date":1700000000,"type":"h","station_id":"st1"}]`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"openweather_api.get_geocoding_direct", map[string]any{"q": "London", "limit": 1}},
		{"openweather_api.get_geocoding_reverse", map[string]any{"lat": 51.5, "lon": -0.1}},
		{"openweather_api.get_geocoding_by_zip", map[string]any{"zip": "SW1A"}},
		{"openweather_api.get_current_weather", map[string]any{"q": "London", "units": "metric"}},
		{"openweather_api.get_5_day_forecast", map[string]any{"id": 2643743, "mode": "json"}},
		{"openweather_api.get_circle_city_weather", map[string]any{"lat": 51.5, "lon": -0.1, "cnt": 2}},
		{"openweather_api.get_air_pollution_current", map[string]any{"lat": 51.5, "lon": -0.1}},
		{"openweather_api.get_air_pollution_forecast", map[string]any{"lat": 51.5, "lon": -0.1}},
		{"openweather_api.get_air_pollution_history", map[string]any{"lat": 51.5, "lon": -0.1, "start": 1700000000, "end": 1700003600}},
		{"openweather_api.get_uv_index", map[string]any{"lat": 51.5, "lon": -0.1}},
		{"openweather_api.get_uv_index_forecast", map[string]any{"lat": 51.5, "lon": -0.1, "cnt": 1}},
		{"openweather_api.get_uv_index_history", map[string]any{"lat": 51.5, "lon": -0.1, "start": 1700000000, "end": 1700000000}},
		{"openweather_api.get_weather_map_tile", map[string]any{"layer": "temp", "z": 2, "x": 1, "y": 1}},
		{"openweather_api.add_weather_station", map[string]any{"external_id": "e1", "name": "Station", "latitude": 1, "longitude": 2, "altitude": 3}},
		{"openweather_api.update_weather_station", map[string]any{"station_id": "st1", "name": "Updated"}},
		{"openweather_api.delete_weather_station", map[string]any{"station_id": "st1"}},
		{"openweather_api.list_weather_stations", map[string]any{}},
		{"openweather_api.get_weather_station", map[string]any{"station_id": "st1"}},
		{"openweather_api.submit_station_measurements", map[string]any{"measurements": []any{map[string]any{"date": 1700000000}}}},
		{"openweather_api.get_station_measurements", map[string]any{"station_id": "st1", "type": "h", "limit": 1, "from": 1700000000, "to": 1700003600}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			out, err := executor.Execute(t.Context(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: openweatherAPICredentials,
			})
			if err != nil || out == nil {
				t.Fatalf("%s: %v, out=%v", tc.action, err, out)
			}
		})
	}

	out, err := executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "openweather_api.get_weather_map_tile",
		Input:    map[string]any{"layer": "temp", "z": 2, "x": 1, "y": 1}, Credentials: openweatherAPICredentials,
	})
	if err != nil || out.(map[string]any)["tileBase64"] != base64.StdEncoding.EncodeToString([]byte("PNGDATA")) {
		t.Fatalf("tile = %v, %v", out, err)
	}
}

func TestOpenweatherAPIValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOpenweatherAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"ow-secret rejected"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"openweather_api.get_geocoding_direct", map[string]any{}},
		{"openweather_api.get_current_weather", map[string]any{}},
		{"openweather_api.get_current_weather", map[string]any{"q": "London", "zip": "SW1A"}},
		{"openweather_api.get_current_weather", map[string]any{"lat": 1}},
		{"openweather_api.get_5_day_forecast", map[string]any{"q": "London", "mode": "xml"}},
		{"openweather_api.get_air_pollution_history", map[string]any{"lat": 1, "lon": 2, "start": 10, "end": 5}},
		{"openweather_api.update_weather_station", map[string]any{"station_id": "st1"}},
		{"openweather_api.get_weather_triggers", map[string]any{"triggers": []any{}}},
	} {
		t.Run(tc.action, func(t *testing.T) {
			_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: openweatherAPICredentials,
			})
			providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
		})
	}

	for _, bad := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: "openweather_api.list_weather_stations", Credentials: bad,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}

	_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "openweather_api.list_weather_stations", Credentials: openweatherAPICredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "ow-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "openweather_api.unknown", Credentials: openweatherAPICredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newOpenweatherAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "openweather_api.list_weather_stations", Credentials: openweatherAPICredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
