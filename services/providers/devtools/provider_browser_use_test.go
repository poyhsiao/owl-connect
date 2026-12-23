package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const browserUseTestCredentials = `{"apiKey":"test-key"}`

func newBrowserUseTestExecutor(t *testing.T, handler http.HandlerFunc) *browserUseExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBrowserUseExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func browserUseTestHandler(t *testing.T) http.HandlerFunc {
	t.Helper()

	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Browser-Use-API-Key") != "test-key" {
			t.Errorf("api key = %q", r.Header.Get("X-Browser-Use-API-Key"))
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/sessions":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["task"] != "open page" || body["model"] != "bu-mini" {
				t.Errorf("body = %#v", body)
			}
			_, _ = io.WriteString(w, `{"id":"s1","status":"created","title":null}`)
		case r.Method == http.MethodGet && r.URL.Path == "/sessions/s1":
			_, _ = io.WriteString(w, `{"id":"s1","status":"idle"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/sessions":
			if r.URL.Query().Get("page") != "2" || r.URL.Query().Get("page_size") != "10" {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `{"sessions":[{"id":"s1"}],"total":1,"page":2,"pageSize":10}`)
		case r.Method == http.MethodGet && r.URL.Path == "/sessions/s1/messages":
			if r.URL.Query().Get("after") != "m0" || r.URL.Query().Get("limit") != "5" {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `{"messages":[{"id":"m1","role":"assistant"}],"hasMore":false}`)
		case r.Method == http.MethodPost && r.URL.Path == "/sessions/s1/stop":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["strategy"] != "task" {
				t.Errorf("body = %#v", body)
			}
			_, _ = io.WriteString(w, `{"id":"s1","status":"stopped"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/billing/account":
			_, _ = io.WriteString(w, `{"totalCreditsBalanceUsd":1.5,"planInfo":{"planName":"free"}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

func TestBrowserUseActions(t *testing.T) {
	t.Parallel()

	executor := newBrowserUseTestExecutor(t, browserUseTestHandler(t))

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "browser_use.run_task",
		Input:       map[string]any{"task": "  open page  ", "model": "bu-mini"},
		Credentials: browserUseTestCredentials,
	})
	if err != nil {
		t.Fatalf("run_task: %v", err)
	}
	if out.(map[string]any)["sessionId"] != "s1" {
		t.Fatalf("run_task = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browser_use.get_session", Input: map[string]any{"sessionId": "s1"}, Credentials: browserUseTestCredentials})
	if err != nil {
		t.Fatalf("get_session: %v", err)
	}
	if out.(map[string]any)["session"].(map[string]any)["status"] != "idle" {
		t.Fatalf("get_session = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browser_use.list_sessions", Input: map[string]any{"page": float64(2), "pageSize": float64(10)}, Credentials: browserUseTestCredentials})
	if err != nil {
		t.Fatalf("list_sessions: %v", err)
	}
	if out.(map[string]any)["total"] != float64(1) {
		t.Fatalf("list_sessions = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browser_use.list_session_messages", Input: map[string]any{"sessionId": "s1", "after": "m0", "limit": float64(5)}, Credentials: browserUseTestCredentials})
	if err != nil {
		t.Fatalf("list_session_messages: %v", err)
	}
	if len(out.(map[string]any)["messages"].([]any)) != 1 {
		t.Fatalf("messages = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browser_use.stop_session", Input: map[string]any{"sessionId": "s1", "strategy": "task"}, Credentials: browserUseTestCredentials})
	if err != nil {
		t.Fatalf("stop_session: %v", err)
	}
	if out.(map[string]any)["session"].(map[string]any)["status"] != "stopped" {
		t.Fatalf("stop_session = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browser_use.get_billing_account", Credentials: browserUseTestCredentials})
	if err != nil {
		t.Fatalf("get_billing_account: %v", err)
	}
	if out.(map[string]any)["account"].(map[string]any)["totalCreditsBalanceUsd"] != float64(1.5) {
		t.Fatalf("account = %#v", out)
	}
}

func TestBrowserUseErrors(t *testing.T) {
	t.Parallel()

	var status int
	var body string
	executor := newBrowserUseTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	status, body = http.StatusTooManyRequests, `{"detail":"slow down"}`
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browser_use.get_billing_account", Credentials: browserUseTestCredentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusUnauthorized, `{"detail":"bad key"}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browser_use.get_billing_account", Credentials: browserUseTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusNotFound, `{"detail":"missing"}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browser_use.get_session", Input: map[string]any{"sessionId": "s1"}, Credentials: browserUseTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusInternalServerError, `{"detail":"boom"}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browser_use.get_session", Input: map[string]any{"sessionId": "s1"}, Credentials: browserUseTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusOK, `not json`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browser_use.get_session", Input: map[string]any{"sessionId": "s1"}, Credentials: browserUseTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusOK, `{"status":"created"}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browser_use.run_task", Input: map[string]any{"task": "go"}, Credentials: browserUseTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browser_use.run_task", Credentials: browserUseTestCredentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browser_use.get_session", Credentials: browserUseTestCredentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browser_use.get_billing_account"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browser_use.unknown", Credentials: browserUseTestCredentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
