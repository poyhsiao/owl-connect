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

const tushareTestCredentials = `{"apiKey":"test-secret"}`

func newTushareTestExecutor(t *testing.T, handler http.HandlerFunc) *TushareExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTushareExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

const tushareSuccessBody = `{"code":0,"request_id":"r1","msg":"ok","data":{"fields":["ts_code","close"],"items":[["000001.SZ",12.5]]}}`

func TestTushareActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"tushare.query_data", map[string]any{"apiName": "daily", "fields": []any{"ts_code", "close"}, "params": map[string]any{"ts_code": "000001.SZ"}}},
		{"tushare.list_stocks", map[string]any{"exchange": "SSE"}},
		{"tushare.get_trade_calendar", map[string]any{"startDate": "20240101", "endDate": "20240131"}},
		{"tushare.get_daily_quotes", map[string]any{"tsCode": "000001.SZ"}},
		{"tushare.get_daily_basic", map[string]any{"tradeDate": "20240102"}},
		{"tushare.get_adjustment_factors", map[string]any{"startDate": "20240101", "endDate": "20240131"}},
		{"tushare.get_shareholder_trades", map[string]any{"tsCode": "000001.SZ"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newTushareTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost {
					t.Errorf("method = %s", r.Method)
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatalf("decode request: %v", err)
				}
				if body["token"] != "test-secret" {
					t.Errorf("missing token in body")
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(tushareSuccessBody))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: tushareTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) failed: %v", tc.action, err)
			}
			record, ok := result.(map[string]any)
			if !ok || record["requestId"] != "r1" {
				t.Fatalf("Execute(%s) = %#v", tc.action, result)
			}
			if tc.action == "tushare.query_data" {
				rows, ok := record["rows"].([]map[string]any)
				if !ok || len(rows) != 1 || rows[0]["ts_code"] != "000001.SZ" {
					t.Fatalf("query_data rows = %#v", record["rows"])
				}
			}
		})
	}
}

func TestTushareValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newTushareTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(tushareSuccessBody))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tushare.query_data", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tushare.query_data", Credentials: tushareTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tushare.get_daily_quotes", Credentials: tushareTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tushare.unknown", Credentials: tushareTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newTushareTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"code":2003,"msg":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "tushare.query_data", Credentials: tushareTestCredentials, Input: map[string]any{"apiName": "daily"},
	})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	apiErr := newTushareTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"code":2002,"msg":"no permission"}`))
	})
	_, err = apiErr.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "tushare.list_stocks", Credentials: tushareTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
