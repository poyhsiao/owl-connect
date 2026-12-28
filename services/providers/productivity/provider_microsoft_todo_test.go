package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const microsoft_todoTestCredentials = `{"accessToken":"test-secret","tokenType":"Bearer"}`

func newMicrosoftTodoTestExecutor(t *testing.T, handler http.HandlerFunc) *MicrosoftTodoExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMicrosoftTodoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestMicrosoftTodoActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "microsoft_todo.get_task", input: map[string]any{"listId": "sample", "taskId": "sample"}},
		{action: "microsoft_todo.get_task_list", input: map[string]any{"listId": "sample"}},
		{action: "microsoft_todo.create_checklist_item", input: map[string]any{"displayName": "sample", "listId": "sample", "taskId": "sample"}},
		{action: "microsoft_todo.create_task", input: map[string]any{"listId": "sample", "title": "sample"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newMicrosoftTodoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("authorization") != "Bearer test-secret" {
					t.Errorf("missing auth header: %q", r.Header.Get("authorization"))
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: microsoft_todoTestCredentials, Input: tc.input,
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

func TestMicrosoftTodoValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newMicrosoftTodoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "microsoft_todo.get_task", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "microsoft_todo.create_checklist_item", Credentials: microsoft_todoTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "microsoft_todo" + ".unknown", Credentials: microsoft_todoTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newMicrosoftTodoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "microsoft_todo.get_task", Credentials: microsoft_todoTestCredentials, Input: map[string]any{"listId": "sample", "taskId": "sample"}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newMicrosoftTodoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "microsoft_todo.get_task", Credentials: microsoft_todoTestCredentials, Input: map[string]any{"listId": "sample", "taskId": "sample"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
