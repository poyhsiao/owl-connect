package finance

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const zyhubTestCredentials = `{"apiKey":"test-secret"}`

func newZyhubTestExecutor(t *testing.T, handler http.HandlerFunc) *ZyhubExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewZyhubExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestZyhubActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action   string
		wantPath string
		wantArgs map[string]string
		input    map[string]any
	}{
		{
			"zyhub.get_financial_report", "/api-call/cnFinanceReportsFull",
			map[string]string{"paperCode": "600519", "source": "lrb", "rDate": "2025-12-31"},
			map[string]any{"symbol": "600519", "reportType": "income_statement", "reportDate": "2025-12-31"},
		},
		{
			"zyhub.get_sector_constituents", "/api-call/cnSectorComponentsRanking",
			map[string]string{"node": "BK1", "ret": "price,volume", "asc": "0", "num": "20", "hnew": "1", "hcnew": "0"},
			map[string]any{
				"sectorSymbol": "BK1", "fields": []any{"price", "volume"}, "sortDirection": "desc",
				"pageSize": 20, "includeNewStocks": true, "includeRecentStocks": false,
			},
		},
		{
			"zyhub.get_batch_forex_quotes", "/api-call/forexQuotesBatch",
			map[string]string{"from": "USD", "to": "EUR,JPY"},
			map[string]any{"baseCurrency": "USD", "targetCurrencies": []any{"EUR", "JPY"}},
		},
		{
			"zyhub.list_limit_up_stocks", "/api-call/cnMarketLimitUpPool",
			map[string]string{},
			nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newZyhubTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("X-Auth-Token"); got != "test-secret" {
					t.Errorf("X-Auth-Token = %q", got)
				}
				for key, want := range tc.wantArgs {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"data":[{"symbol":"600519"}]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: zyhubTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			response, ok := record["response"].(map[string]any)
			if !ok || response["data"] == nil {
				t.Fatalf("response = %#v", record["response"])
			}
		})
	}
}

func TestZyhubValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newZyhubTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"data":[]}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zyhub.list_limit_up_stocks", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zyhub.get_sector_constituents", Credentials: zyhubTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zyhub.list_stock_connect_holdings", Credentials: zyhubTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zyhub.unknown", Credentials: zyhubTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newZyhubTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zyhub.list_limit_up_stocks", Credentials: zyhubTestCredentials})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newZyhubTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zyhub.list_limit_up_stocks", Credentials: zyhubTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
