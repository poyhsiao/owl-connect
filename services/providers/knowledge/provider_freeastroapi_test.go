package knowledge

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func freeastroapiTestExecutor(t *testing.T, handler http.HandlerFunc) *freeastroapiExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFreeastroapiExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func freeastroapiExecute(executor *freeastroapiExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFreeastroapiCalculateBazi(t *testing.T) {
	t.Parallel()
	var method, path, apiKey, idempotency string
	var body []byte
	executor := freeastroapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		apiKey, idempotency = r.Header.Get("x-api-key"), r.Header.Get("Idempotency-Key")
		body, _ = io.ReadAll(r.Body)
		_, _ = io.WriteString(w, `{"year":2026,"pillar":"丙午"}`)
	})

	out, err := freeastroapiExecute(executor, "freeastroapi.calculate_bazi", map[string]any{
		"year": float64(2026), "month": float64(6), "day": float64(1),
		"latitude": 25.0, "longitude": 121.5, "timezone": "Asia/Taipei",
		"includeTenGods": true, "idempotencyKey": "idem-1",
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if method != http.MethodPost || path != "/api/v1/chinese/bazi" || apiKey != "secret" || idempotency != "idem-1" {
		t.Fatalf("request = %s %s key=%q idem=%q", method, path, apiKey, idempotency)
	}
	if !strings.Contains(string(body), `"lat":25`) || !strings.Contains(string(body), `"tz_str":"Asia/Taipei"`) ||
		!strings.Contains(string(body), `"include_ten_gods":true`) || strings.Contains(string(body), "idempotencyKey") {
		t.Fatalf("body = %s", body)
	}
	if out.(map[string]any)["chart"].(map[string]any)["pillar"] != "丙午" {
		t.Fatalf("output = %#v", out)
	}
}

func TestFreeastroapiSearchCitiesAndCalendar(t *testing.T) {
	t.Parallel()
	var path string
	var query map[string][]string
	executor := freeastroapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, query = r.URL.Path, r.URL.Query()
		if strings.HasPrefix(path, "/api/v2/geo/search") {
			_, _ = io.WriteString(w, `{"results":[{"name":"Taipei","country":"TW","lat":25.03,"lng":121.56}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"date":"2026-06-01"}`)
	})

	out, err := freeastroapiExecute(executor, "freeastroapi.search_cities", map[string]any{
		"query": "taipei", "country": "tw",
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("search_cities: %v", err)
	}
	if path != "/api/v2/geo/search" || query["q"][0] != "taipei" || query["country"][0] != "TW" {
		t.Fatalf("request = %s query=%#v", path, query)
	}
	city := out.(map[string]any)["cities"].([]any)[0].(map[string]any)
	if city["name"] != "Taipei" || city["latitude"] != 25.03 || city["state"] != nil {
		t.Fatalf("city = %#v", city)
	}
	out, err = freeastroapiExecute(executor, "freeastroapi.get_chinese_calendar", map[string]any{
		"date": "2026-06-01", "language": "en",
	}, `{"apiKey":"secret"}`)
	if err != nil || path != "/api/v1/chinese/calendar/2026-06-01" || out.(map[string]any)["calendar"].(map[string]any)["date"] != "2026-06-01" {
		t.Fatalf("calendar: path=%s out=%#v err=%v", path, out, err)
	}
}

func TestFreeastroapiAllActionRoutes(t *testing.T) {
	t.Parallel()
	paths := map[string]string{}
	executor := freeastroapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		paths[r.URL.Path] = r.Method
		_, _ = io.WriteString(w, `{"ok":true}`)
	})

	actions := map[string]map[string]any{
		"freeastroapi.calculate_bazi":               {"year": float64(2026), "month": float64(1), "day": float64(1)},
		"freeastroapi.calculate_bazi_synastry":      {"personA": map[string]any{"year": float64(2026), "month": float64(1), "day": float64(1)}, "personB": map[string]any{"year": float64(2026), "month": float64(1), "day": float64(1)}},
		"freeastroapi.correct_bazi_time":            {"year": float64(2026), "month": float64(1), "day": float64(1)},
		"freeastroapi.calculate_bazi_flow":          {"year": float64(2026), "month": float64(1), "day": float64(1), "targetYear": float64(2027)},
		"freeastroapi.calculate_bazi_life_curve":    {"year": float64(2026), "month": float64(1), "day": float64(1)},
		"freeastroapi.analyze_bazi_constitution":    {"year": float64(2026), "month": float64(1), "day": float64(1)},
		"freeastroapi.get_current_pillars":          nil,
		"freeastroapi.get_bazi_dictionary":          nil,
		"freeastroapi.get_moon_phase":               nil,
		"freeastroapi.get_moon_calendar":            nil,
		"freeastroapi.list_sky_events":              nil,
		"freeastroapi.calculate_ephemeris":          {"start": "2026-01-01T00:00:00Z", "end": "2026-02-01"},
		"freeastroapi.calculate_transit_timeline":   nil,
		"freeastroapi.calculate_vedic_chart":        nil,
		"freeastroapi.calculate_numerology_profile": nil,
	}
	for action, input := range actions {
		if _, err := freeastroapiExecute(executor, action, input, `{"apiKey":"secret"}`); err != nil {
			t.Errorf("%s: %v", action, err)
		}
	}
	if len(paths) != len(actions) {
		t.Fatalf("paths hit = %d, want %d (%#v)", len(paths), len(actions), paths)
	}
}

func TestFreeastroapiValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := freeastroapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"freeastroapi.search_cities", nil},
		{"freeastroapi.search_cities", map[string]any{"query": "a"}},
		{"freeastroapi.calculate_bazi", map[string]any{"year": float64(2026), "month": float64(2), "day": float64(30)}},
		{"freeastroapi.calculate_bazi_flow", map[string]any{"year": float64(2026), "month": float64(1), "day": float64(1), "targetYear": float64(2027), "targetYearEnd": float64(2028)}},
	} {
		_, err := freeastroapiExecute(executor, test.action, test.input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := freeastroapiExecute(executor, "freeastroapi.unknown", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	_, err = freeastroapiExecute(executor, "freeastroapi.get_current_pillars", nil, `{}`)
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"message":"limit"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"detail":"Invalid API key secret","code":"AUTH"}`, "authorization_failed"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := freeastroapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := freeastroapiExecute(executor, "freeastroapi.get_current_pillars", nil, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if err != nil && strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked: %v", err)
		}
	}
}
