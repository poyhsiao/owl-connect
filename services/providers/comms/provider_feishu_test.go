package comms

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const feishuTestCredentials = `{"accessToken":"test-secret","tokenType":"Bearer"}`

func newFeishuTestExecutor(t *testing.T, handler http.HandlerFunc) *FeishuExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFeishuExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestFeishuActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "feishu.batch_get_messages", input: map[string]any{"messageIds": []any{"x"}}},
		{action: "feishu.diff_markdown_file", input: map[string]any{"fileToken": "sample"}},
		{action: "feishu.add_approval_cc", input: map[string]any{"instanceCode": "sample", "userIds": []any{"x"}}},
		{action: "feishu.add_chat_members", input: map[string]any{"chatId": "sample", "memberIdType": "sample", "memberIds": []any{"x"}}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newFeishuTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("authorization") != "Bearer test-secret" {
					t.Errorf("missing bearer auth: %q", r.Header.Get("authorization"))
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: feishuTestCredentials, Input: tc.input,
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

func TestFeishuValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newFeishuTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "feishu.batch_get_messages", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "feishu.add_approval_cc", Credentials: feishuTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "feishu" + ".unknown", Credentials: feishuTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newFeishuTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "feishu.batch_get_messages", Credentials: feishuTestCredentials, Input: map[string]any{"messageIds": []any{"x"}}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newFeishuTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "feishu.batch_get_messages", Credentials: feishuTestCredentials, Input: map[string]any{"messageIds": []any{"x"}}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
