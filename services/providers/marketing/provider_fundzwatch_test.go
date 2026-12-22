package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestFundzwatchExecutorActions(t *testing.T) {
	t.Parallel()
	var method, path, query, authorization string
	var body map[string]any
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, query, authorization = r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("authorization")
		body = nil
		if raw, _ := io.ReadAll(r.Body); len(raw) > 0 {
			_ = json.Unmarshal(raw, &body)
		}
		switch r.URL.Path {
		case "/v1/funded_hiring":
			_, _ = io.WriteString(
				w,
				`{"funded_hiring":[{"name":"a"}],"summary":{"count":1},"meta":{"tier":"free"},"attribution":{"source":"fundz"}}`,
			)
		case "/v1/renewal_radar":
			_, _ = io.WriteString(
				w,
				`{"renewal_radar":[{"name":"b"}],"summary":{},"meta":{"attribution":{"license":"fundz"}}}`,
			)
		case "/v1/stacked_borrowers":
			_, _ = io.WriteString(w, `{"stacked_borrowers":[],"summary":{},"meta":{}}`)
		case "/v1/benefit_plans":
			_, _ = io.WriteString(w, `{"benefit_plans":[],"summary":{},"meta":{}}`)
		case "/v1/money_in_motion":
			_, _ = io.WriteString(w, `{"money_in_motion":[],"summary":{},"meta":{}}`)
		case "/v1/lenders":
			_, _ = io.WriteString(w, `{"lenders":[{"name":"lender"}],"meta":{"page":1}}`)
		case "/v1/brokers":
			_, _ = io.WriteString(w, `{"brokers":[{"name":"broker"}],"meta":{}}`)
		case "/v1/watch/signals":
			_, _ = io.WriteString(w, `{"signals_found":1,"signals":[{"id":"s"}]}`)
		case "/v1/watch/events":
			_, _ = io.WriteString(w, `{"total":2,"events":[{"id":"e"}]}`)
		case "/v1/watch/market/pulse":
			_, _ = io.WriteString(w, `{"pulse":{"index":1}}`)
		case "/v1/watch/market/brief":
			_, _ = io.WriteString(w, `{"brief":{"text":"x"}}`)
		case "/v1/watch/usage":
			_, _ = io.WriteString(
				w,
				`{"tier":"free","current_period":"2026-12","api_calls_used":3,"ai_score_calls_used":1,"limits":{"daily":100}}`,
			)
		case "/v1/watch/watchlist":
			if r.Method == http.MethodPost {
				_, _ = io.WriteString(w, `{"added":1,"already_tracked":0,"not_found":0,"total_tracked":1}`)
			} else {
				_, _ = io.WriteString(w, `{"companies":[{"domain":"a.com"}],"total":1,"limit":50}`)
			}
		case "/v1/watch/watchlist/events":
			_, _ = io.WriteString(w, `{"events":[],"total":0,"tracked_companies":1,"period_days":7}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	executor := NewFundzwatchExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	key := `{"apiKey":"test-key"}`
	run := func(t *testing.T, action string, input map[string]any, credentials string) map[string]any {
		t.Helper()
		out, err := executor.Execute(
			context.Background(),
			contract.ExecuteRequest{ActionID: action, Input: input, Credentials: credentials},
		)
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		result, ok := out.(map[string]any)
		if !ok {
			t.Fatalf("%s output = %#v", action, out)
		}
		return result
	}

	result := run(t, "fundzwatch.get_funded_and_hiring", map[string]any{"query": " acme ", "state": "ca"}, "")
	if path != "/v1/funded_hiring" || method != http.MethodGet {
		t.Fatalf("request = %s %s", method, path)
	}
	if !strings.Contains(query, "query=acme") || !strings.Contains(query, "state=CA") {
		t.Fatalf("query = %s", query)
	}
	if authorization != "" {
		t.Fatalf("keyless authorization = %q", authorization)
	}
	if len(result["companies"].([]any)) != 1 || result["summary"].(map[string]any)["count"] != float64(1) {
		t.Fatalf("cohort = %#v", result)
	}
	if result["attribution"].(map[string]any)["source"] != "fundz" {
		t.Fatalf("attribution = %#v", result["attribution"])
	}

	result = run(t, "fundzwatch.get_renewal_radar", map[string]any{}, "")
	if result["attribution"].(map[string]any)["license"] != "fundz" {
		t.Fatalf("meta attribution = %#v", result["attribution"])
	}

	run(t, "fundzwatch.get_stacked_borrowers", map[string]any{}, "")
	run(t, "fundzwatch.get_benefit_plans", map[string]any{}, "")
	run(t, "fundzwatch.get_money_in_motion", map[string]any{}, "")

	result = run(t, "fundzwatch.get_lenders", map[string]any{"query": "bank", "page": 2}, "")
	if path != "/v1/lenders" || !strings.Contains(query, "page=2") || !strings.Contains(query, "q=bank") {
		t.Fatalf("lenders request = %s?%s", path, query)
	}
	if len(result["lenders"].([]any)) != 1 {
		t.Fatalf("lenders = %#v", result)
	}

	run(t, "fundzwatch.get_brokers", map[string]any{"query": "brk", "state": "ny", "page": 1}, "")
	if !strings.Contains(query, "q=brk") || !strings.Contains(query, "state=NY") || !strings.Contains(query, "page=1") {
		t.Fatalf("brokers query = %s", query)
	}

	result = run(t, "fundzwatch.get_scored_leads", map[string]any{
		"minScore": 10, "maxResults": 5, "buyingStages": []any{"new"}, "industries": []any{"tech"},
	}, key)
	if method != http.MethodPost || path != "/v1/watch/signals" || authorization != "Bearer test-key" {
		t.Fatalf("signals request = %s %s %q", method, path, authorization)
	}
	if body["min_score"] != float64(10) || body["max_results"] != float64(5) {
		t.Fatalf("signals body = %#v", body)
	}
	if body["buying_stages"].([]any)[0] != "new" || body["industries"].([]any)[0] != "tech" {
		t.Fatalf("signals body = %#v", body)
	}
	if result["signalsFound"] != 1 || len(result["signals"].([]any)) != 1 {
		t.Fatalf("signals = %#v", result)
	}

	result = run(t, "fundzwatch.get_events", map[string]any{
		"types": []any{"funding", "hiring"}, "days": 7, "limit": 10, "offset": 3,
		"industries": []any{"tech"}, "locations": []any{"US"},
	}, key)
	if !strings.Contains(query, "types=funding%2Chiring") || !strings.Contains(query, "days=7") ||
		!strings.Contains(query, "limit=10") || !strings.Contains(query, "offset=3") ||
		!strings.Contains(query, "industries=tech") || !strings.Contains(query, "locations=US") {
		t.Fatalf("events query = %s", query)
	}
	if result["total"] != 2 {
		t.Fatalf("events = %#v", result)
	}

	result = run(t, "fundzwatch.get_market_pulse", map[string]any{}, key)
	if result["pulse"].(map[string]any)["index"] != float64(1) {
		t.Fatalf("pulse = %#v", result)
	}
	run(t, "fundzwatch.get_market_brief", map[string]any{}, key)

	result = run(t, "fundzwatch.get_usage", map[string]any{}, key)
	if result["tier"] != "free" || result["apiCallsUsed"] != 3 || result["aiScoreCallsUsed"] != 1 {
		t.Fatalf("usage = %#v", result)
	}
	if value, exists := result["lastApiCall"]; !exists || value != nil {
		t.Fatalf("lastApiCall = %#v", result["lastApiCall"])
	}

	result = run(t, "fundzwatch.get_watchlist", map[string]any{}, key)
	if result["total"] != 1 || result["limit"] != 50 {
		t.Fatalf("watchlist = %#v", result)
	}

	result = run(t, "fundzwatch.add_to_watchlist", map[string]any{"domains": []any{"a.com", "b.com"}}, key)
	if method != http.MethodPost || len(body["domains"].([]any)) != 2 || result["totalTracked"] != 1 {
		t.Fatalf("add = %s %#v %#v", method, body, result)
	}

	result = run(t, "fundzwatch.get_watchlist_events", map[string]any{"days": 7, "types": []any{"funding"}}, key)
	if !strings.Contains(query, "days=7") || !strings.Contains(query, "types=funding") {
		t.Fatalf("watchlist events query = %s", query)
	}
	if result["trackedCompanies"] != 1 || result["periodDays"] != 7 {
		t.Fatalf("watchlist events = %#v", result)
	}
}

func TestFundzwatchExecutorErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	body := `{}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewFundzwatchExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	key := `{"apiKey":"test-key"}`

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "fundzwatch.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	status, body = http.StatusTooManyRequests, `{"message":"slow down"}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "fundzwatch.get_funded_and_hiring"})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusUnauthorized, `{"message":"bad key"}`
	_, err = executor.Execute(
		context.Background(),
		contract.ExecuteRequest{ActionID: "fundzwatch.get_funded_and_hiring", Credentials: key},
	)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusServiceUnavailable, `{"error":"down"}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "fundzwatch.get_funded_and_hiring"})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusOK, `not json`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "fundzwatch.get_funded_and_hiring"})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusOK, `{"funded_hiring":{},"summary":{},"meta":{}}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "fundzwatch.get_funded_and_hiring"})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "fundzwatch.get_events"})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	_, err = executor.Execute(
		context.Background(),
		contract.ExecuteRequest{ActionID: "fundzwatch.get_scored_leads", Input: map[string]any{"buyingStages": "new"}},
	)
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(
		context.Background(),
		contract.ExecuteRequest{ActionID: "fundzwatch.get_lenders", Input: map[string]any{"page": 0}},
	)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}
