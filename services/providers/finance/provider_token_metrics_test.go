package finance

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const tokenMetricsTestCredentials = `{"apiKey":"tm-secret"}`

func newTokenMetricsTestExecutor(t *testing.T, handler http.HandlerFunc) *tokenMetricsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTokenMetricsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTokenMetricsActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery map[string]string
	}{
		{action: "token_metrics.list_tokens", input: map[string]any{"symbol": "BTC", "limit": 5}, wantPath: "/tokens", wantQuery: map[string]string{"symbol": "BTC", "limit": "5"}},
		{action: "token_metrics.get_prices", input: map[string]any{"token_id": 1}, wantPath: "/price", wantQuery: map[string]string{"token_id": "1"}},
		{action: "token_metrics.list_top_market_cap_tokens", input: map[string]any{"top_k": 10}, wantPath: "/top-market-cap-tokens", wantQuery: map[string]string{"top_k": "10"}},
		{action: "token_metrics.list_trading_signals", input: map[string]any{"signal": "BULLISH", "startDate": "2026-01-01"}, wantPath: "/trading-signals", wantQuery: map[string]string{"signal": "BULLISH", "startDate": "2026-01-01"}},
		{action: "token_metrics.list_hourly_ohlcv", input: map[string]any{"token_id": 1}, wantPath: "/hourly-ohlcv", wantQuery: map[string]string{"token_id": "1"}},
		{action: "token_metrics.list_daily_ohlcv", input: map[string]any{"token_id": 1}, wantPath: "/daily-ohlcv", wantQuery: map[string]string{"token_id": "1"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTokenMetricsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("x-api-key"); got != "tm-secret" {
					t.Errorf("x-api-key = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query %s = %q, want %q", key, got, want)
					}
				}
				_, _ = w.Write([]byte(`{"success":true,"data":[]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: tokenMetricsTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestTokenMetricsValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTokenMetricsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"tm-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "token_metrics.list_tokens", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "token_metrics.list_tokens", Credentials: tokenMetricsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tm-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "token_metrics.unknown", Credentials: tokenMetricsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
