package productivity

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func calendarificTestExecutor(t *testing.T, handler http.HandlerFunc) *calendarificExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCalendarificExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor
}

func calendarificExecute(executor *calendarificExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: action, Input: input, Credentials: credentials})
}

func TestCalendarificExecutorListCountries(t *testing.T) {
	t.Parallel()
	var query url.Values
	executor := calendarificTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/countries" {
			t.Errorf("path = %s", r.URL.Path)
		}
		query = r.URL.Query()
		_, _ = io.WriteString(w, `{"meta":{"code":200},"response":{"countries":[{"country_name":"Taiwan","iso-3166":"TW","total_holidays":4,"supported_languages":1}]}}`)
	})

	out, err := calendarificExecute(executor, "calendarific.list_supported_countries", nil, `{"apiKey":"secret key"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if query.Get("api_key") != "secret key" {
		t.Fatalf("api_key = %q", query.Get("api_key"))
	}
	result, _ := out.(map[string]any)
	meta, _ := result["meta"].(map[string]any)
	if meta["code"] != 200 {
		t.Fatalf("meta = %#v", meta)
	}
	countries, _ := result["countries"].([]any)
	country, _ := countries[0].(map[string]any)
	if country["name"] != "Taiwan" || country["isoCode"] != "TW" || country["totalHolidays"] != 4 {
		t.Fatalf("country = %#v", country)
	}
}

func TestCalendarificExecutorGetHolidays(t *testing.T) {
	t.Parallel()
	executor := calendarificTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if query.Get("country") != "TW" || query.Get("year") != "2026" || query.Get("month") != "2" ||
			query.Get("type") != "national,religious" || query.Get("uuid") != "true" {
			t.Errorf("query = %v", query)
		}
		_, _ = io.WriteString(w, `{"meta":{"code":200},"response":{"holidays":[{"name":"NY","date":{"iso":"2026-01-01","datetime":{"year":2026,"month":1,"day":1}},"type":["national"],"uuid":"u"}]}}`)
	})

	out, err := calendarificExecute(executor, "calendarific.get_holidays", map[string]any{
		"country": " tw ", "year": 2026, "month": 2, "type": []any{"national", "religious"}, "uuid": true,
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	holidays, _ := result["holidays"].([]any)
	holiday, _ := holidays[0].(map[string]any)
	if holiday["name"] != "NY" || holiday["dateIso"] != "2026-01-01" || holiday["primaryType"] != "national" {
		t.Fatalf("holiday = %#v", holiday)
	}
}

func TestCalendarificExecutorInvalidInput(t *testing.T) {
	t.Parallel()
	executor := calendarificTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{
		{},
		{"country": "TW"},
		{"year": 2026},
		{"country": "", "year": 2026},
		{"country": "TW", "year": 1.5},
	} {
		_, err := calendarificExecute(executor, "calendarific.get_holidays", input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := calendarificExecute(executor, "calendarific.unknown", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestCalendarificExecutorUpstreamError(t *testing.T) {
	t.Parallel()
	for _, status := range []int{http.StatusInternalServerError, http.StatusTooManyRequests} {
		executor := calendarificTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"meta":{"error_detail":"nope"}}`)
		})

		_, err := calendarificExecute(executor, "calendarific.list_supported_languages", nil, `{"apiKey":"secret"}`)
		if status == http.StatusTooManyRequests {
			providertest.AssertRuntimeCode(t, err, "rate_limited")
			continue
		}
		providertest.AssertRuntimeCode(t, err, "provider_error")
	}
}

func TestCalendarificExecutorCredentialError(t *testing.T) {
	t.Parallel()
	executor := calendarificTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", `{}`, `{"apiKey":"  "}`, `not-json`} {
		_, err := calendarificExecute(executor, "calendarific.list_supported_countries", nil, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
