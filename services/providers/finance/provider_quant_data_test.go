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

const quantDataTestCredentials = `{"apiKey":"quant-secret"}`

func newQuantDataTestExecutor(t *testing.T, handler http.HandlerFunc) *quantDataExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewQuantDataExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestQuantDataActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		wantPath string
	}{
		{action: "quant_data.get_gainers_losers", wantPath: "/v1/options/tool/gainers-losers"},
		{action: "quant_data.get_order_flow_consolidated", wantPath: "/v1/options/tool/order-flow/consolidated"},
		{action: "quant_data.get_exposure_by_strike", wantPath: "/v1/options/tool/exposure-by-strike"},
		{action: "quant_data.get_exposure_by_expiration", wantPath: "/v1/options/tool/exposure-by-expiration"},
		{action: "quant_data.get_net_drift", wantPath: "/v1/options/tool/net-drift"},
		{action: "quant_data.get_net_flow", wantPath: "/v1/options/tool/net-flow"},
		{action: "quant_data.get_iv_rank", wantPath: "/v1/options/tool/iv-rank"},
		{action: "quant_data.get_volatility_skew", wantPath: "/v1/options/tool/volatility-skew"},
		{action: "quant_data.get_dark_flow", wantPath: "/v1/equities/tool/dark-flow"},
		{action: "quant_data.get_dark_pool_levels", wantPath: "/v1/equities/tool/dark-pool-levels"},
		{action: "quant_data.get_equity_prints", wantPath: "/v1/equities/tool/equity-prints"},
		{action: "quant_data.get_news_articles", wantPath: "/v1/news/tool/news-articles"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			input := map[string]any{"symbol": "AAPL"}
			executor := newQuantDataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want POST %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer quant-secret" {
					t.Errorf("authorization = %q", got)
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["symbol"] != "AAPL" {
					t.Errorf("body = %#v, err = %v", body, err)
				}
				_, _ = w.Write([]byte(`{"data":[{"symbol":"AAPL"}]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: quantDataTestCredentials, Input: input,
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

func TestQuantDataValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newQuantDataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"type":"https://quantdata.us/errors/bad-request","detail":"quant-secret invalid"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quant_data.get_gainers_losers", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "quant_data.get_gainers_losers", Credentials: quantDataTestCredentials,
		Input: map[string]any{"sessionDate": "2026-01-01", "timeRange": "1D"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "quant_data.get_gainers_losers", Credentials: quantDataTestCredentials,
		Input: map[string]any{"includes": []any{"AAPL"}, "excludes": []any{"MSFT"}},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quant_data.get_gainers_losers", Credentials: quantDataTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "quant-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quant_data.unknown", Credentials: quantDataTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newQuantDataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"type":"https://quantdata.us/errors/rate-limit-exceeded","detail":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quant_data.get_gainers_losers", Credentials: quantDataTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
