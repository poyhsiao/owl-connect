package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const walletapTestCredentials = `{"apiKey":"test-secret"}`

func newWalletapTestExecutor(t *testing.T, handler http.HandlerFunc) *WalletapExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWalletapExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestWalletapActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "walletap.get_pass", input: map[string]any{"id": "p1", "templateId": "t1"}},
		{action: "walletap.get_template", input: map[string]any{"id": "p1", "templateId": "t1"}},
		{action: "walletap.create_pass", input: map[string]any{"id": "p1", "passes": []any{"x"}, "templateId": "t1"}},
		{action: "walletap.notify_pass", input: map[string]any{"content": "sample", "id": "p1", "passId": "sample", "templateId": "t1", "title": "sample"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newWalletapTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("x-api-key") != "test-secret" {
					t.Errorf("missing auth header")
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: walletapTestCredentials, Input: tc.input,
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

func TestWalletapValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWalletapTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "walletap.get_pass", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "walletap.create_pass", Credentials: walletapTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "walletap" + ".unknown", Credentials: walletapTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newWalletapTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "walletap.get_pass", Credentials: walletapTestCredentials, Input: map[string]any{"id": "p1", "templateId": "t1"}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newWalletapTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "walletap.get_pass", Credentials: walletapTestCredentials, Input: map[string]any{"id": "p1", "templateId": "t1"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
