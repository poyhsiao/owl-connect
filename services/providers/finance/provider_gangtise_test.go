package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func gangtiseTestExecutor(t *testing.T, handler http.HandlerFunc) *gangtiseExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/application/auth/oauth/open/loginV2" {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["apiKey"] == "gt-key" && body["secretKey"] == "gt-secret" {
				_, _ = w.Write([]byte(`{"code":"000000","data":{"accessToken":"session-token","userName":"Alice"}}`))
				return
			}
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":"999002","msg":"bad credentials gt-key"}`))
			return
		}
		if r.Header.Get("Authorization") != "Bearer session-token" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":"999002","msg":"missing token"}`))
			return
		}
		handler(w, r)
	})
	executor := NewGangtiseExecutor()
	executor.baseURL = server.URL
	return executor
}

func TestGangtiseActions(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"gt-key","secretKey":"gt-secret"}`

	t.Run("search securities and quotes", func(t *testing.T) {
		t.Parallel()
		paths := []string{}
		executor := gangtiseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			paths = append(paths, r.URL.Path)
			switch r.URL.Path {
			case "/application/open-reference/securities/search":
				_, _ = w.Write([]byte(`{"code":"000000","data":{"list":[{"gtsCode":"600519.SH","gtsName":"<em>Moutai</em>","category":"stock","matchScore":0.9}]}}`))
			case "/application/open-quote/quote/realtime":
				_, _ = w.Write([]byte(`{"code":"000000","data":[["600519.SH",1500.5]]}`))
			default:
				t.Errorf("unexpected path %s", r.URL.Path)
			}
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gangtise.search_securities", Credentials: credentials, Input: map[string]any{"keyword": "Moutai"},
		})
		if err != nil {
			t.Fatalf("search_securities: %v", err)
		}
		results := out.(map[string]any)["results"].([]any)
		if len(results) != 1 || results[0].(map[string]any)["name"] != "Moutai" {
			t.Fatalf("results = %#v", results)
		}
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gangtise.get_realtime_quotes", Credentials: credentials,
			Input: map[string]any{"securities": []any{"600519.SH"}},
		})
		if err != nil {
			t.Fatalf("get_realtime_quotes: %v", err)
		}
		if len(paths) != 2 {
			t.Fatalf("paths = %v", paths)
		}
	})

	t.Run("daily kline and financial statements", func(t *testing.T) {
		t.Parallel()
		seen := map[string]bool{}
		executor := gangtiseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			seen[r.URL.Path] = true
			_, _ = w.Write([]byte(`{"code":"000000","data":[["600519.SH","2026-01-01",1500]]}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gangtise.get_daily_kline", Credentials: credentials,
			Input: map[string]any{"market": "a_share", "securities": []any{"600519.SH"}, "startDate": "2026-01-01", "endDate": "2026-02-01"},
		})
		if err != nil {
			t.Fatalf("get_daily_kline: %v", err)
		}
		if out.(map[string]any)["market"] != "a_share" || !seen["/application/open-quote/kline/daily"] {
			t.Fatalf("out = %#v seen = %v", out, seen)
		}
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gangtise.get_financial_statements", Credentials: credentials,
			Input: map[string]any{"market": "a_share", "statement": "income", "granularity": "accumulated", "securities": []any{"600519.SH"}},
		})
		if err != nil {
			t.Fatalf("get_financial_statements: %v", err)
		}
		if !seen["/application/open-fundamental/financial-report/income-statement/accumulated"] {
			t.Fatalf("seen = %v", seen)
		}
	})

	t.Run("other action families", func(t *testing.T) {
		t.Parallel()
		seen := map[string]bool{}
		executor := gangtiseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			seen[r.URL.Path] = true
			_, _ = w.Write([]byte(`{"code":"000000","data":{"list":[{"title":"Report"}],"total":1}}`))
		})
		for _, tc := range []struct {
			action, path string
			input        map[string]any
		}{
			{"gangtise.get_minute_kline", "/application/open-quote/kline/minute", map[string]any{"securities": []any{"600519.SH"}, "startTime": "2026-01-01", "endTime": "2026-01-02"}},
			{"gangtise.get_valuation_metrics", "/application/open-fundamental/valuation-analysis", map[string]any{"securities": []any{"600519.SH"}, "startDate": "2026-01-01", "endDate": "2026-02-01"}},
			{"gangtise.get_earnings_forecast", "/application/open-fundamental/earning-forecast", map[string]any{"securities": []any{"600519.SH"}, "startDate": "2026-01-01", "endDate": "2026-02-01"}},
			{"gangtise.get_main_business_breakdown", "/application/open-fundamental/main-business", map[string]any{"securities": []any{"600519.SH"}, "startDate": "2026-01-01", "endDate": "2026-02-01", "breakdown": "product"}},
			{"gangtise.get_top_shareholders", "/application/open-fundamental/capital-structure/top-holders", map[string]any{"securities": []any{"600519.SH"}, "holderType": "top10"}},
			{"gangtise.get_fund_flow", "/application/open-quote/fund-flow/daily", map[string]any{"securities": []any{"600519.SH"}, "startDate": "2026-01-01", "endDate": "2026-02-01"}},
			{"gangtise.search_company_indicators", "/application/open-indicator/EDE/search", map[string]any{"keyword": "ROE"}},
			{"gangtise.get_company_indicators", "/application/open-indicator/EDE/cross-section", map[string]any{"mode": "cross_section", "indicatorCodes": []any{"ROE"}, "securities": []any{"600519.SH"}}},
			{"gangtise.search_reports", "/application/open-insight/broker-report/getList", map[string]any{}},
			{"gangtise.search_meeting_summaries", "/application/open-insight/summary/v2/getList", map[string]any{}},
			{"gangtise.search_announcements", "/application/open-insight/announcement/getList", map[string]any{"market": "a_share"}},
		} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: credentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if !seen[tc.path] {
				t.Fatalf("%s did not call %s (seen %v)", tc.action, tc.path, seen)
			}
		}
	})
}

func TestGangtiseErrors(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"gt-key","secretKey":"gt-secret"}`

	t.Run("input validation", func(t *testing.T) {
		t.Parallel()
		executor := NewGangtiseExecutor()
		for _, tc := range []struct {
			action string
			input  map[string]any
		}{
			{"gangtise.search_securities", map[string]any{}},
			{"gangtise.get_daily_kline", map[string]any{"market": "unknown"}},
			{"gangtise.get_top_shareholders", map[string]any{"securities": []any{"600519.SH"}}},
			{"gangtise.get_company_indicators", map[string]any{"mode": "time_series", "indicatorCodes": []any{"ROE", "PE"}, "securities": []any{"600519.SH", "000858.SZ"}}},
			{"gangtise.unknown", map[string]any{}},
		} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: tc.action, Credentials: credentials, Input: tc.input})
			if tc.action == "gangtise.unknown" {
				providertest.AssertRuntimeCode(t, err, "action_not_found")
			} else {
				providertest.AssertRuntimeCode(t, err, "invalid_input")
			}
		}
	})

	t.Run("credential errors", func(t *testing.T) {
		t.Parallel()
		executor := NewGangtiseExecutor()
		for _, cred := range []string{"", "not-json", `{"apiKey":""}`, `{"apiKey":"gt-key"}`} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "gangtise.search_securities", Credentials: cred, Input: map[string]any{"keyword": "Moutai"},
			})
			providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
		}
	})

	t.Run("upstream errors and secret redaction", func(t *testing.T) {
		t.Parallel()
		executor := gangtiseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"code":"999006","msg":"slow down gt-key"}`))
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gangtise.search_securities", Credentials: credentials, Input: map[string]any{"keyword": "Moutai"},
		})
		if err == nil || strings.Contains(err.Error(), "gt-key") {
			t.Fatalf("expected redacted error, got %v", err)
		}
		providertest.AssertRuntimeCode(t, err, "rate_limited")

		badLogin := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":"999002","msg":"invalid key"}`))
		})
		failing := NewGangtiseExecutor()
		failing.baseURL = badLogin.URL
		_, err = failing.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gangtise.search_securities", Credentials: credentials, Input: map[string]any{"keyword": "Moutai"},
		})
		providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	})
}
