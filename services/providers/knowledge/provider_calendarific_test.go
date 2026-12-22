package knowledge

import (
	"app/services/contract"
	"app/services/providers/providertest"
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"
)

func calendarificTestExecutor(t *testing.T, handler http.HandlerFunc) *calendarificExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCalendarificExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func calendarificExecute(executor *calendarificExecutor, action string, input map[string]any) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: `{"apiKey":"secret"}`,
	})
}

func TestCalendarificExecutorListsCountriesAndLanguages(t *testing.T) {
	t.Parallel()
	paths := make(map[string]bool)
	executor := calendarificTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		paths[r.URL.Path] = true
		if r.URL.Query().Get("api_key") != "secret" {
			t.Errorf("api_key = %q", r.URL.Query().Get("api_key"))
		}
		switch r.URL.Path {
		case "/countries":
			_, _ = io.WriteString(w, `{"meta":{"code":200},"response":{"countries":[{"country_name":"Taiwan","iso-3166":"TW","total_holidays":18,"supported_languages":2}]}}`)
		case "/languages":
			_, _ = io.WriteString(w, `{"meta":{"code":200},"response":{"languages":[{"key":"zh","value":"Chinese"}]}}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	countries, err := calendarificExecute(executor, "calendarific.list_supported_countries", nil)
	if err != nil {
		t.Fatalf("countries: %v", err)
	}
	country := countries.(map[string]any)["countries"].([]any)[0].(map[string]any)
	if country["name"] != "Taiwan" || country["isoCode"] != "TW" || country["totalHolidays"] != float64(18) {
		t.Fatalf("country = %#v", country)
	}

	languages, err := calendarificExecute(executor, "calendarific.list_supported_languages", nil)
	if err != nil {
		t.Fatalf("languages: %v", err)
	}
	language := languages.(map[string]any)["languages"].([]any)[0].(map[string]any)
	if language["code"] != "zh" || language["name"] != "Chinese" {
		t.Fatalf("language = %#v", language)
	}
	if !paths["/countries"] || !paths["/languages"] {
		t.Fatalf("paths = %#v", paths)
	}
}

func TestCalendarificExecutorGetHolidaysSendsFilters(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := calendarificTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/holidays" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"meta":{"code":200},"response":{"holidays":[{"name":"New Year","description":"","date":{"iso":"2026-01-01","datetime":{"year":2026,"month":1,"day":1}},"type":["national"],"locations":"TW","states":"all","uuid":"abc"}]}}`)
	})

	out, err := calendarificExecute(executor, "calendarific.get_holidays", map[string]any{
		"country":  "tw",
		"year":     float64(2026),
		"month":    float64(1),
		"day":      float64(1),
		"location": "TW",
		"type":     []any{"national", "local"},
		"language": "zh",
		"uuid":     true,
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	want := map[string]string{
		"api_key":  "secret",
		"country":  "TW",
		"year":     "2026",
		"month":    "1",
		"day":      "1",
		"location": "TW",
		"type":     "national,local",
		"language": "zh",
		"uuid":     "true",
	}
	for name, value := range want {
		if got := lastQuery.Get(name); got != value {
			t.Fatalf("%s = %q, want %q", name, got, value)
		}
	}

	holiday := out.(map[string]any)["holidays"].([]any)[0].(map[string]any)
	if holiday["name"] != "New Year" || holiday["primaryType"] != "national" || holiday["uuid"] != "abc" {
		t.Fatalf("holiday = %#v", holiday)
	}
}

func TestCalendarificExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := calendarificTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	cases := []map[string]any{
		{},
		{"country": "TW"},
		{"country": "TWN", "year": float64(2026)},
		{"country": "TW", "year": float64(1800)},
		{"country": "TW", "year": float64(2026), "month": float64(13)},
		{"country": "TW", "year": float64(2026), "day": float64(0)},
	}
	for _, input := range cases {
		_, err := calendarificExecute(executor, "calendarific.get_holidays", input)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := calendarificExecute(executor, "calendarific.unknown", nil)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestCalendarificExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"meta":{"code":429,"error_detail":"quota"}}`, "rate_limited"},
		{"server error", http.StatusInternalServerError, `{"meta":{"code":500,"error_message":"boom"}}`, "provider_error"},
		{"bad key", http.StatusUnauthorized, `{"error":"invalid key"}`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := calendarificTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := calendarificExecute(executor, "calendarific.list_supported_countries", nil)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestCalendarificExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := calendarificTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "calendarific.list_supported_countries",
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
