package finance

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const longbridgeTestCredentials = `{"accessToken":"test-secret","tokenType":"Bearer"}`

func newLongbridgeTestExecutor(t *testing.T, handler http.HandlerFunc) *LongbridgeExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLongbridgeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestLongbridgeActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "longbridge.ah_premium", input: map[string]any{"count": 1, "market": "US", "period": "sample", "symbol": "AAPL.US"}},
		{action: "longbridge.ah_premium_intraday", input: map[string]any{"market": "US", "symbol": "AAPL.US"}},
		{action: "longbridge.market_stock_events", input: map[string]any{"market": "US", "symbol": "AAPL.US"}},
		{action: "longbridge.screener_search", input: map[string]any{"market": "US", "symbol": "AAPL.US"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newLongbridgeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("authorization") != "Bearer test-secret" {
					t.Errorf("missing auth header: %q", r.Header.Get("authorization"))
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: longbridgeTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) failed: %v", tc.action, err)
			}
			record, ok := result.(map[string]any)
			if !ok || record["ok"] != true {
				t.Fatalf("Execute(%s) = %#v", tc.action, result)
			}
		})
	}
}

func TestLongbridgeValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newLongbridgeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "longbridge.ah_premium", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "longbridge.ah_premium", Credentials: longbridgeTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "longbridge" + ".unknown", Credentials: longbridgeTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newLongbridgeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "longbridge.ah_premium", Credentials: longbridgeTestCredentials, Input: map[string]any{"count": 1, "market": "US", "period": "sample", "symbol": "AAPL.US"}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newLongbridgeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "longbridge.ah_premium", Credentials: longbridgeTestCredentials, Input: map[string]any{"count": 1, "market": "US", "period": "sample", "symbol": "AAPL.US"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
