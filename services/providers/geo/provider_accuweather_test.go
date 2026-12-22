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

func newAccuweatherTestExecutor(t *testing.T, handler http.HandlerFunc) *accuweatherExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAccuweatherExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestAccuweatherSearchLocations(t *testing.T) {
	t.Parallel()

	var query url.Values
	executor := newAccuweatherTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/locations/v1/cities/search" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Errorf("Authorization = %q", got)
		}
		query = r.URL.Query()
		_, _ = io.WriteString(w, `[{
			"Key":"123","LocalizedName":"台北","EnglishName":"Taipei","Type":"City","Rank":10,
			"Country":{"ID":"TW","LocalizedName":"Taiwan"},
			"AdministrativeArea":{"ID":"TPE","LocalizedName":"Taipei City"}
		}]`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "accuweather.search_locations",
		Credentials: `{"apiKey":"secret"}`,
		Input: map[string]any{
			"query":    "Taipei",
			"language": "zh-tw",
			"details":  true,
			"offset":   float64(2),
			"alias":    float64(1),
		},
	})
	if err != nil {
		t.Fatalf("search locations: %v", err)
	}
	if query.Get("q") != "Taipei" || query.Get("language") != "zh-tw" || query.Get("details") != "true" ||
		query.Get("offset") != "2" || query.Get("alias") != "1" {
		t.Fatalf("query = %v", query)
	}

	record := out.(map[string]any)
	locations := record["locations"].([]any)
	location := locations[0].(map[string]any)
	if location["key"] != "123" || location["localizedName"] != "台北" || location["englishName"] != "Taipei" ||
		location["type"] != "City" || location["rank"] != 10 {
		t.Fatalf("location = %#v", location)
	}
	if country := location["country"].(map[string]any); country["ID"] != "TW" {
		t.Fatalf("country = %#v", country)
	}
	if location["raw"] == nil || record["raw"] == nil {
		t.Fatalf("raw missing: %#v", record)
	}
}

func TestAccuweatherGetLocationByGeoposition(t *testing.T) {
	t.Parallel()

	var query url.Values
	executor := newAccuweatherTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/locations/v1/cities/geoposition/search" {
			t.Errorf("path = %q", r.URL.Path)
		}
		query = r.URL.Query()
		_, _ = io.WriteString(w, `{
			"Key":"456","LocalizedName":"Taipei","EnglishName":"Taipei","Type":"City","Rank":20,
			"Country":{"ID":"TW"},"AdministrativeArea":{"ID":"TPE"}
		}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "accuweather.get_location_by_geoposition",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"latitude": 25.03, "longitude": 121.56, "topLevel": true, "details": false},
	})
	if err != nil {
		t.Fatalf("geoposition: %v", err)
	}
	if query.Get("q") != "25.03,121.56" || query.Get("toplevel") != "true" || query.Get("details") != "false" {
		t.Fatalf("query = %v", query)
	}

	record := out.(map[string]any)
	location := record["location"].(map[string]any)
	if location["key"] != "456" || location["rank"] != 20 {
		t.Fatalf("location = %#v", location)
	}
}

func TestAccuweatherGetCurrentConditions(t *testing.T) {
	t.Parallel()

	executor := newAccuweatherTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() != "/currentconditions/v1/123%20456" {
			t.Errorf("path = %q", r.URL.EscapedPath())
		}
		if r.URL.Query().Get("details") != "true" {
			t.Errorf("query = %v", r.URL.Query())
		}
		_, _ = io.WriteString(w, `[{
			"LocalObservationDateTime":"2026-12-20T10:00:00+08:00",
			"WeatherText":"Sunny","WeatherIcon":1,"HasPrecipitation":false,"PrecipitationType":null,
			"IsDayTime":true,"Temperature":{"Metric":{"Value":20.5,"Unit":"C"}},
			"MobileLink":"https://m.example","Link":"https://example"
		}]`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "accuweather.get_current_conditions",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"locationKey": "123 456", "details": true},
	})
	if err != nil {
		t.Fatalf("current conditions: %v", err)
	}

	record := out.(map[string]any)
	condition := record["conditions"].([]any)[0].(map[string]any)
	if condition["weatherText"] != "Sunny" || condition["weatherIcon"] != 1 || condition["isDayTime"] != true {
		t.Fatalf("condition = %#v", condition)
	}
	if condition["precipitationType"] != nil {
		t.Fatalf("precipitationType = %#v", condition["precipitationType"])
	}
	if temperature := condition["temperature"].(map[string]any); temperature["Metric"] == nil {
		t.Fatalf("temperature = %#v", temperature)
	}
}

func TestAccuweatherGetDailyForecast(t *testing.T) {
	t.Parallel()

	executor := newAccuweatherTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/forecasts/v1/daily/5day/123" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.URL.Query().Get("metric") != "true" {
			t.Errorf("query = %v", r.URL.Query())
		}
		_, _ = io.WriteString(w, `{
			"Headline":{"Text":"Rain expected"},
			"DailyForecasts":[{"Date":"2026-12-20","Temperature":{"Minimum":{"Value":10}}}]
		}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "accuweather.get_daily_forecast",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"locationKey": "123", "duration": "5day", "metric": true},
	})
	if err != nil {
		t.Fatalf("daily forecast: %v", err)
	}

	record := out.(map[string]any)
	if headline := record["headline"].(map[string]any); headline["Text"] != "Rain expected" {
		t.Fatalf("headline = %#v", headline)
	}
	if forecasts := record["dailyForecasts"].([]any); len(forecasts) != 1 {
		t.Fatalf("dailyForecasts = %#v", forecasts)
	}
	if record["raw"] == nil {
		t.Fatal("raw missing")
	}
}

func TestAccuweatherGetHourlyForecast(t *testing.T) {
	t.Parallel()

	executor := newAccuweatherTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/forecasts/v1/hourly/12hour/123" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = io.WriteString(w, `[{"DateTime":"2026-12-20T10:00:00+08:00","Temperature":{"Value":21}}]`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "accuweather.get_hourly_forecast",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"locationKey": "123", "duration": "12hour"},
	})
	if err != nil {
		t.Fatalf("hourly forecast: %v", err)
	}

	record := out.(map[string]any)
	if forecasts := record["forecasts"].([]any); len(forecasts) != 1 {
		t.Fatalf("forecasts = %#v", forecasts)
	}
}

func TestAccuweatherInputValidation(t *testing.T) {
	t.Parallel()

	executor := newAccuweatherTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `[]`)
	})
	credentials := `{"apiKey":"secret"}`

	tests := []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"search missing query", "accuweather.search_locations", map[string]any{}},
		{"search blank query", "accuweather.search_locations", map[string]any{"query": "  "}},
		{"search negative offset", "accuweather.search_locations", map[string]any{"query": "x", "offset": float64(-1)}},
		{"search alias range", "accuweather.search_locations", map[string]any{"query": "x", "alias": float64(3)}},
		{"search non boolean details", "accuweather.search_locations", map[string]any{"query": "x", "details": "yes"}},
		{"search short language", "accuweather.search_locations", map[string]any{"query": "x", "language": "z"}},
		{"geoposition missing latitude", "accuweather.get_location_by_geoposition", map[string]any{"longitude": 1.0}},
		{"geoposition latitude range", "accuweather.get_location_by_geoposition", map[string]any{"latitude": 91.0, "longitude": 1.0}},
		{"geoposition longitude range", "accuweather.get_location_by_geoposition", map[string]any{"latitude": 1.0, "longitude": -181.0}},
		{"geoposition non numeric latitude", "accuweather.get_location_by_geoposition", map[string]any{"latitude": "north", "longitude": 1.0}},
		{"current missing location key", "accuweather.get_current_conditions", map[string]any{}},
		{"daily missing duration", "accuweather.get_daily_forecast", map[string]any{"locationKey": "123"}},
		{"daily unsupported duration", "accuweather.get_daily_forecast", map[string]any{"locationKey": "123", "duration": "2day"}},
		{"hourly missing location key", "accuweather.get_hourly_forecast", map[string]any{"duration": "12hour"}},
		{"hourly unsupported duration", "accuweather.get_hourly_forecast", map[string]any{"locationKey": "123", "duration": "6hour"}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: credentials,
				Input:       test.input,
			})
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		})
	}
}

func TestAccuweatherCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newAccuweatherTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `[]`)
	})

	for _, credentials := range []string{"", "not-json", `{"apiKey":"  "}`, `{"baseUrl":"https://example.test"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "accuweather.search_locations",
			Credentials: credentials,
			Input:       map[string]any{"query": "x"},
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusUnprocessableEntity {
			t.Fatalf("credentials %q: status = %v", credentials, err)
		}
	}
}

func TestAccuweatherUpstreamErrors(t *testing.T) {
	t.Parallel()

	status := http.StatusOK
	body := `[]`
	executor := newAccuweatherTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})
	request := contract.ExecuteRequest{
		ActionID:    "accuweather.search_locations",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"query": "x"},
	}

	tests := []struct {
		name       string
		status     int
		body       string
		code       string
		wantStatus int
		message    string
	}{
		{"forbidden is throttling", http.StatusForbidden, `{"Message":"Forbidden"}`, "rate_limited", http.StatusTooManyRequests, "Forbidden"},
		{"too many requests", http.StatusTooManyRequests, `{"message":"Slow down"}`, "rate_limited", http.StatusTooManyRequests, "Slow down"},
		{"unauthorized", http.StatusUnauthorized, `{"Message":"Bad key"}`, "provider_error", http.StatusBadGateway, "Bad key"},
		{"bad request", http.StatusBadRequest, `{"Message":"Bad query"}`, "provider_error", http.StatusBadRequest, "Bad query"},
		{"not found", http.StatusNotFound, ``, "provider_error", http.StatusBadRequest, "Not Found"},
		{"server error", http.StatusInternalServerError, `plain text`, "provider_error", http.StatusBadGateway, "Internal Server Error"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			status, body = test.status, test.body

			_, err := executor.Execute(context.Background(), request)
			providertest.AssertRuntimeCode(t, err, test.code)

			var runtimeError *contract.RuntimeError
			if !errors.As(err, &runtimeError) || runtimeError.Status != test.wantStatus ||
				runtimeError.Message != test.message {
				t.Fatalf("error = %#v", err)
			}
		})
	}
}

func TestAccuweatherOutputNormalizationErrors(t *testing.T) {
	t.Parallel()

	body := ``
	executor := newAccuweatherTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, body)
	})

	tests := []struct {
		name   string
		action string
		input  map[string]any
		body   string
	}{
		{"search non array", "accuweather.search_locations", map[string]any{"query": "x"}, `{}`},
		{"search location missing key", "accuweather.search_locations", map[string]any{"query": "x"}, `[{"LocalizedName":"X"}]`},
		{"geoposition non object", "accuweather.get_location_by_geoposition", map[string]any{"latitude": 1.0, "longitude": 2.0}, `[]`},
		{"current non array", "accuweather.get_current_conditions", map[string]any{"locationKey": "123"}, `{}`},
		{"current condition missing text", "accuweather.get_current_conditions", map[string]any{"locationKey": "123"}, `[{"WeatherIcon":1}]`},
		{"daily missing forecasts", "accuweather.get_daily_forecast", map[string]any{"locationKey": "123", "duration": "1day"}, `{"Headline":{}}`},
		{"hourly non array", "accuweather.get_hourly_forecast", map[string]any{"locationKey": "123", "duration": "1hour"}, `{}`},
		{"invalid json", "accuweather.get_hourly_forecast", map[string]any{"locationKey": "123", "duration": "1hour"}, `not json`},
		{"empty body", "accuweather.get_hourly_forecast", map[string]any{"locationKey": "123", "duration": "1hour"}, ``},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			body = test.body

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: `{"apiKey":"secret"}`,
				Input:       test.input,
			})
			providertest.AssertRuntimeCode(t, err, "provider_error")
		})
	}
}

func TestAccuweatherUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newAccuweatherTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `[]`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "accuweather.missing",
		Credentials: `{"apiKey":"secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
