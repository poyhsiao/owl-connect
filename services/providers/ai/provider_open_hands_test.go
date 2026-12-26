package ai

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const openHandsCredentials = `{"apiKey":"oh-secret"}`

func newOpenHandsTestExecutor(t *testing.T, handler http.HandlerFunc) *openHandsExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOpenHandsExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor
}

func TestOpenHandsActions(t *testing.T) {
	t.Parallel()

	var startBody map[string]any
	var messageBody map[string]any
	executor := newOpenHandsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer oh-secret" {
			t.Errorf("missing bearer auth")
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/app-conversations":
			_ = json.NewDecoder(r.Body).Decode(&startBody)
			_, _ = w.Write([]byte(`{"id":"task-1","app_conversation_id":"conv-1","status":"WORKING"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/app-conversations/start-tasks":
			_, _ = w.Write([]byte(`[{"id":"task-1","app_conversation_id":"conv-1"}]`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/app-conversations":
			if r.URL.Query().Get("ids") != "conv-1" {
				t.Errorf("ids = %q", r.URL.Query().Get("ids"))
			}
			_, _ = w.Write([]byte(`[{"id":"conv-1","title":"Hello"}]`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/app-conversations/search":
			if !strings.Contains(r.URL.RawQuery, "limit=5") || !strings.Contains(r.URL.RawQuery, "title__contains=Hello") {
				t.Errorf("query = %q", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"items":[{"id":"conv-1"}],"next_page_id":"p2"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/app-conversations/conv-1/send-message":
			_ = json.NewDecoder(r.Body).Decode(&messageBody)
			_, _ = w.Write([]byte(`{"success":true,"sandbox_status":"RUNNING"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"detail":"not found"}`))
		}
	})

	out, err := executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "open_hands.start_conversation", Credentials: openHandsCredentials,
		Input: map[string]any{"message": "fix the bug", "run": true, "title": "Bug"},
	})
	if err != nil {
		t.Fatalf("start_conversation: %v", err)
	}
	task, ok := out.(map[string]any)["task"].(map[string]any)
	if !ok || task["status"] != "WORKING" || out.(map[string]any)["conversation_url"] == nil {
		t.Fatalf("start_conversation output = %v", out)
	}
	initial, ok := startBody["initial_message"].(map[string]any)
	if !ok || initial["role"] != "user" || initial["run"] != true {
		t.Fatalf("start_conversation body = %v", startBody)
	}

	out, err = executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "open_hands.get_start_task", Credentials: openHandsCredentials,
		Input: map[string]any{"task_id": "task-1"},
	})
	if err != nil || out.(map[string]any)["task"].(map[string]any)["id"] != "task-1" {
		t.Fatalf("get_start_task: %v, %v", err, out)
	}

	out, err = executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "open_hands.get_conversation", Credentials: openHandsCredentials,
		Input: map[string]any{"conversation_id": "conv-1"},
	})
	if err != nil || out.(map[string]any)["conversation"].(map[string]any)["title"] != "Hello" {
		t.Fatalf("get_conversation: %v, %v", err, out)
	}

	out, err = executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "open_hands.list_conversations", Credentials: openHandsCredentials,
		Input: map[string]any{"title__contains": "Hello", "limit": 5, "include_sub_conversations": true},
	})
	if err != nil || out.(map[string]any)["page"].(map[string]any)["next_page_id"] != "p2" {
		t.Fatalf("list_conversations: %v, %v", err, out)
	}

	out, err = executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "open_hands.send_message", Credentials: openHandsCredentials,
		Input: map[string]any{"conversation_id": "conv-1", "message": "continue"},
	})
	if err != nil || out.(map[string]any)["success"] != true || messageBody["role"] != "user" {
		t.Fatalf("send_message: %v, %v, body=%v", err, out, messageBody)
	}
}

func TestOpenHandsValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOpenHandsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"oh-secret rejected"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"open_hands.get_conversation", map[string]any{}},
		{"open_hands.get_start_task", map[string]any{}},
		{"open_hands.send_message", map[string]any{"conversation_id": "conv-1"}},
		{"open_hands.start_conversation", map[string]any{}},
	} {
		_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: openHandsCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	for _, bad := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: "open_hands.list_conversations", Credentials: bad,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}

	_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "open_hands.list_conversations", Credentials: openHandsCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "oh-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "open_hands.unknown", Credentials: openHandsCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newOpenHandsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"detail":"slow down"}`))
	})
	_, err = limited.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "open_hands.list_conversations", Credentials: openHandsCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
