package finance

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const metatraderTestCredentials = `{"apiKey":"mt5-secret"}`

func TestMetaTraderAPIExecutorActions(t *testing.T) {
	t.Parallel()

	var lastRequest *http.Request
	var lastBody string
	status := http.StatusOK
	body := `{}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastRequest = r
		raw, _ := io.ReadAll(r.Body)
		lastBody = string(raw)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewMetaTraderAPIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/"
	execute := func(action string, creds string, input map[string]any) (any, error) {
		t.Helper()

		return executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: creds,
		})
	}

	status, body = http.StatusOK, `{"sessions":[{"id":"s1"}]}`
	out, err := execute("metatraderapi.list_sessions", metatraderTestCredentials, nil)
	if err != nil {
		t.Fatalf("list_sessions: %v", err)
	}
	if lastRequest.URL.Path != "/sessions/" || lastRequest.Header.Get("Authorization") != "Bearer mt5-secret" {
		t.Fatalf("list_sessions = %s %s", lastRequest.Method, lastRequest.URL.Path)
	}
	sessions, _ := out.(map[string]any)["sessions"].([]any)
	if len(sessions) != 1 {
		t.Fatalf("list_sessions = %#v", out)
	}

	status, body = http.StatusOK, `{"session_id":"s1"}`
	if _, err := execute("metatraderapi.start_session", metatraderTestCredentials, map[string]any{
		"accountId": "1001", "password": "pw", "server": "Demo", "platform": "mt5",
	}); err != nil {
		t.Fatalf("start_session: %v", err)
	}
	if lastRequest.Method != http.MethodPost || lastRequest.URL.Path != "/sessions/start/" || !strings.Contains(lastBody, `"account_id":"1001"`) {
		t.Fatalf("start_session = %s %s %s", lastRequest.Method, lastRequest.URL.Path, lastBody)
	}

	sessionCases := []struct {
		action, suffix, key, response string
	}{
		{"metatraderapi.stop_session", "stop/", "result", `{"stopped":true}`},
		{"metatraderapi.get_account_info", "account-info/", "accountInfo", `{"balance":100}`},
		{"metatraderapi.get_equity", "equity/", "equity", `{"value":100}`},
		{"metatraderapi.get_margin", "margin/", "margin", `{"free":50}`},
		{"metatraderapi.list_orders", "orders/", "orders", `{"orders":[]}`},
		{"metatraderapi.ping_session", "ping/", "ping", `{"ok":true}`},
		{"metatraderapi.list_positions", "positions/", "positions", `{"positions":[]}`},
		{"metatraderapi.get_session_status", "status/", "status", `{"connected":true}`},
		{"metatraderapi.list_symbols", "symbols/", "symbols", `{"symbols":["EURUSD"]}`},
	}
	for _, tc := range sessionCases {
		status, body = http.StatusOK, tc.response
		out, err := execute(tc.action, metatraderTestCredentials, map[string]any{"sessionId": "s1"})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if lastRequest.URL.Path != "/sessions/s1/"+tc.suffix {
			t.Fatalf("%s path = %s", tc.action, lastRequest.URL.Path)
		}
		if out.(map[string]any)[tc.key] == nil {
			t.Fatalf("%s = %#v", tc.action, out)
		}
	}

	status, body = http.StatusOK, `{"deals":[{"ticket":1}]}`
	out, err = execute("metatraderapi.list_deals", metatraderTestCredentials, map[string]any{"sessionId": "s1", "daysBack": 7})
	if err != nil {
		t.Fatalf("list_deals: %v", err)
	}
	if lastRequest.URL.Path != "/sessions/s1/history/deals/" || lastRequest.URL.Query().Get("days_back") != "7" {
		t.Fatalf("list_deals = %s %s", lastRequest.URL.Path, lastRequest.URL.RawQuery)
	}
	if len(out.(map[string]any)["deals"].([]any)) != 1 {
		t.Fatalf("list_deals = %#v", out)
	}

	status, body = http.StatusOK, `{"orders":[{"ticket":2}]}`
	if _, err := execute("metatraderapi.list_history_orders", metatraderTestCredentials, map[string]any{"sessionId": "s1"}); err != nil {
		t.Fatalf("list_history_orders: %v", err)
	}
	if lastRequest.URL.Path != "/sessions/s1/history/orders/" {
		t.Fatalf("list_history_orders path = %s", lastRequest.URL.Path)
	}

	status, body = http.StatusOK, `{"bid":1.1}`
	if _, err := execute("metatraderapi.get_symbol", metatraderTestCredentials, map[string]any{"sessionId": "s1", "symbol": "EURUSD"}); err != nil {
		t.Fatalf("get_symbol: %v", err)
	}
	if lastRequest.URL.Path != "/sessions/s1/symbols/EURUSD/" {
		t.Fatalf("get_symbol path = %s", lastRequest.URL.Path)
	}

	status, body = http.StatusOK, `{"closed":true}`
	if _, err := execute("metatraderapi.close_all_sessions", metatraderTestCredentials, nil); err != nil {
		t.Fatalf("close_all_sessions: %v", err)
	}
	if lastRequest.URL.Path != "/sessions/close-all/" {
		t.Fatalf("close_all_sessions path = %s", lastRequest.URL.Path)
	}

	status, body = http.StatusUnauthorized, `{"detail":"bad token mt5-secret"}`
	_, err = execute("metatraderapi.list_sessions", metatraderTestCredentials, nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "mt5-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	status, body = http.StatusTooManyRequests, `{"detail":"slow"}`
	_, err = execute("metatraderapi.list_sessions", metatraderTestCredentials, nil)
	providertest.AssertRuntimeCode(t, err, "rate_limited")
	_, err = execute("metatraderapi.list_sessions", `{}`, nil)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = execute("metatraderapi.start_session", metatraderTestCredentials, map[string]any{"accountId": "1001"})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = execute("metatraderapi.get_symbol", metatraderTestCredentials, map[string]any{"sessionId": "s1"})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}
