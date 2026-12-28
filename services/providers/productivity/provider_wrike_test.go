package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const wrikeTestCredentials = `{"apiKey":"test-secret"}`

func newWrikeTestExecutor(t *testing.T, handler http.HandlerFunc) *WrikeExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWrikeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestWrikeActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "wrike.get_folders", input: map[string]any{"folderIds": []any{"x"}}},
		{action: "wrike.get_tasks", input: map[string]any{"taskIds": []any{"x"}}},
		{action: "wrike.create_folder", input: map[string]any{"folderId": "sample", "title": "sample"}},
		{action: "wrike.create_task", input: map[string]any{"folderId": "sample", "title": "sample"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newWrikeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("authorization") != "Bearer test-secret" {
					t.Errorf("missing auth header")
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: wrikeTestCredentials, Input: tc.input,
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

func TestWrikeValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWrikeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wrike.get_folders", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wrike.create_folder", Credentials: wrikeTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wrike" + ".unknown", Credentials: wrikeTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newWrikeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wrike.get_folders", Credentials: wrikeTestCredentials, Input: map[string]any{"folderIds": []any{"x"}}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newWrikeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wrike.get_folders", Credentials: wrikeTestCredentials, Input: map[string]any{"folderIds": []any{"x"}}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
