package geo

import (
	"context"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const stormglassTestCredentials = `{"apiKey":"secret"}`

func newStormglassTestExecutor(t *testing.T, handler http.HandlerFunc) *StormglassExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &StormglassExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestStormglassActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		action  string
		input   map[string]any
		path    string
		payload string
		field   string
		want    int
	}{
		{
			name:   "weather point",
			action: "stormglass_io.get_weather_point",
			input: map[string]any{
				"lat": 58.7984, "lng": 17.8081, "params": []any{"windSpeed", " airTemperature "},
				"source": []any{"sg"}, "start": "2026-01-01T00:00:00Z", "end": float64(1767225600),
			},
			path:    "/v2/weather/point",
			payload: `{"hours":[{"time":"2026-01-01T00:00:00Z","windSpeed":{"sg":1}}],"meta":{"dailyQuota":10}}`,
			field:   "hours",
			want:    1,
		},
		{
			name:    "tide extremes",
			action:  "stormglass_io.get_tide_extremes",
			input:   map[string]any{"lat": 1.0, "lng": 2.0, "datum": "MLLW"},
			path:    "/v2/tide/extremes/point",
			payload: `{"data":[{"height":1.2,"time":"2026-01-01T00:00:00Z","type":"high"}],"meta":{"station":{"name":"S"}}}`,
			field:   "extremes",
			want:    1,
		},
		{
			name:    "tide sea level",
			action:  "stormglass_io.get_tide_sea_level",
			input:   map[string]any{"lat": 1.0, "lng": 2.0},
			path:    "/v2/tide/sea-level/point",
			payload: `{"data":[{"time":"2026-01-01T00:00:00Z","sg":0.5}],"meta":{}}`,
			field:   "seaLevels",
			want:    1,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var query map[string][]string
			executor := newStormglassTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != test.path {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				if got := r.Header.Get("Authorization"); got != "secret" {
					t.Errorf("Authorization = %q", got)
				}
				query = r.URL.Query()
				_, _ = w.Write([]byte(test.payload))
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: stormglassTestCredentials,
				Input:       test.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			record := out.(map[string]any)
			if items := record[test.field].([]any); len(items) != test.want {
				t.Errorf("%s = %#v", test.field, items)
			}
			if _, ok := record["meta"].(map[string]any); !ok {
				t.Errorf("meta = %#v", record["meta"])
			}
			if test.name == "weather point" {
				if query["params"][0] != "windSpeed,airTemperature" || query["source"][0] != "sg" {
					t.Errorf("query = %#v", query)
				}
				if query["end"][0] != "1767225600" {
					t.Errorf("end = %#v", query["end"])
				}
			}
		})
	}
}

func TestStormglassInputErrors(t *testing.T) {
	t.Parallel()

	executor := newStormglassTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("invalid input must not reach the upstream")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"stormglass_io.get_weather_point", map[string]any{"lng": 1.0, "params": []any{"windSpeed"}}},
		{"stormglass_io.get_weather_point", map[string]any{"lat": 1.0, "lng": 1.0}},
		{"stormglass_io.get_weather_point", map[string]any{"lat": 1.0, "lng": 1.0, "params": []any{" "}}},
		{"stormglass_io.get_weather_point", map[string]any{"lat": 1.0, "lng": 1.0, "params": []any{"windSpeed"}, "source": []any{}}},
		{"stormglass_io.get_tide_extremes", map[string]any{"lat": 1.0, "lng": 1.0, "start": 1.5}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    test.action,
			Credentials: stormglassTestCredentials,
			Input:       test.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestStormglassErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		status     int
		payload    string
		wantCode   string
		wantStatus int
	}{
		{http.StatusPaymentRequired, `{"message":"quota"}`, "rate_limited", http.StatusTooManyRequests},
		{http.StatusForbidden, `{"error":"bad key"}`, "provider_error", http.StatusBadGateway},
		{http.StatusNotFound, `{"detail":"missing"}`, "provider_error", http.StatusNotFound},
		{http.StatusUnprocessableEntity, `{"message":"bad"}`, "provider_error", http.StatusBadRequest},
		{http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
		{http.StatusOK, `not json`, "provider_error", http.StatusBadGateway},
		{http.StatusOK, `[]`, "provider_error", http.StatusBadGateway},
		{http.StatusOK, `{"hours":"nope"}`, "provider_error", http.StatusBadGateway},
	}
	for _, test := range tests {
		t.Run(http.StatusText(test.status), func(t *testing.T) {
			t.Parallel()

			executor := newStormglassTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = w.Write([]byte(test.payload))
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "stormglass_io.get_weather_point",
				Credentials: stormglassTestCredentials,
				Input:       map[string]any{"lat": 1.0, "lng": 1.0, "params": []any{"windSpeed"}},
			})
			providertest.RequireRuntimeStatus(t, err, test.wantCode, test.wantStatus)
		})
	}
}

func TestStormglassCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newStormglassTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("credential failures must not reach the upstream")
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "stormglass_io.get_tide_extremes",
			Credentials: credentials,
			Input:       map[string]any{"lat": 1.0, "lng": 1.0},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestStormglassUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newStormglassTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("unknown actions must not reach the upstream")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stormglass_io.other"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
