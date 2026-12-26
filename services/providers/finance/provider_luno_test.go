package finance

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func lunoTestExecutor(t *testing.T, handler http.HandlerFunc) *lunoExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLunoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestLunoExecutorActions(t *testing.T) {
	t.Parallel()
	var calls []string
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("keyId:secret"))
	executor := lunoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		if r.Header.Get("Authorization") != wantAuth {
			t.Errorf("authorization = %q, want %q", r.Header.Get("Authorization"), wantAuth)
		}
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"luno.get_ticker", map[string]any{"pair": "XBTZAR"}},
		{"luno.list_tickers", map[string]any{"pairs": []any{"XBTZAR", "ETHZAR"}}},
		{"luno.list_recent_trades", map[string]any{"pair": "XBTZAR", "since": 100}},
		{"luno.get_top_order_book", map[string]any{"pair": "XBTZAR"}},
		{"luno.get_balances", map[string]any{"assets": []any{"XBT", "ZAR"}}},
		{"luno.list_orders", map[string]any{"state": "PENDING", "pair": "XBTZAR", "limit": 5}},
		{"luno.get_order", map[string]any{"id": "ord 1"}},
	}
	for _, test := range cases {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret","keyId":"keyId"}`,
		}); err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
	}
	want := "GET /api/1/ticker?pair=XBTZAR,GET /api/1/tickers?pair=XBTZAR&pair=ETHZAR,GET /api/1/trades?pair=XBTZAR&since=100,GET /api/1/orderbook_top?pair=XBTZAR,GET /api/1/balance?assets=XBT&assets=ZAR,GET /api/1/listorders?limit=5&pair=XBTZAR&state=PENDING,GET /api/1/orders/ord%201"
	if strings.Join(calls, ",") != want {
		t.Fatalf("calls = %v", calls)
	}
}

func TestLunoExecutorValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := lunoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "bad", `{}`, `{"apiKey":"secret"}`, `{"apiKey":"secret","keyId":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "luno.get_balances", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, test := range []struct {
		action string
		input  map[string]any
		code   string
	}{
		{"luno.get_ticker", nil, "invalid_input"},
		{"luno.get_top_order_book", nil, "invalid_input"},
		{"luno.list_recent_trades", nil, "invalid_input"},
		{"luno.list_orders", map[string]any{"state": "UNKNOWN"}, "invalid_input"},
		{"luno.get_order", nil, "invalid_input"},
		{"luno.unknown", nil, "action_not_found"},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret","keyId":"keyId"}`,
		})
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	executor = lunoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":"rate limit for secret"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "luno.get_balances", Credentials: `{"apiKey":"secret","keyId":"keyId"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("credential leaked in error: %v", err)
	}
}
