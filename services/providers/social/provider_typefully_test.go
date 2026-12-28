package social

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const typefullyTestCredentials = `{"apiKey":"test-secret"}`

func newTypefullyTestExecutor(t *testing.T, handler http.HandlerFunc) *TypefullyExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTypefullyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTypefullyActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "typefully.get_current_user", input: map[string]any{"body": map[string]any{"content": "hello"}, "draft_id": "d1", "social_set_id": "s1"}},
		{action: "typefully.get_draft", input: map[string]any{"body": map[string]any{"content": "hello"}, "draft_id": "d1", "social_set_id": "s1"}},
		{action: "typefully.create_draft", input: map[string]any{"body": map[string]any{"content": "hello"}, "draft_id": "d1", "social_set_id": "s1"}},
		{action: "typefully.delete_draft", input: map[string]any{"body": map[string]any{"content": "hello"}, "draft_id": "d1", "social_set_id": "s1"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newTypefullyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("authorization") != "Bearer test-secret" {
					t.Errorf("missing auth header")
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: typefullyTestCredentials, Input: tc.input,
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

func TestTypefullyValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newTypefullyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "typefully.get_current_user", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "typefully.get_draft", Credentials: typefullyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "typefully" + ".unknown", Credentials: typefullyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newTypefullyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "typefully.get_current_user", Credentials: typefullyTestCredentials, Input: map[string]any{"body": map[string]any{"content": "hello"}, "draft_id": "d1", "social_set_id": "s1"}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newTypefullyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "typefully.get_current_user", Credentials: typefullyTestCredentials, Input: map[string]any{"body": map[string]any{"content": "hello"}, "draft_id": "d1", "social_set_id": "s1"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
