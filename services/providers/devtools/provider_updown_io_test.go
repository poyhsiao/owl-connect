package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const updown_ioTestCredentials = `{"apiKey":"test-secret"}`

func newUpdownIoTestExecutor(t *testing.T, handler http.HandlerFunc) *UpdownIoExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewUpdownioExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestUpdownIoActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "updown_io.get_check", input: map[string]any{"token": "abc123"}},
		{action: "updown_io.list_checks", input: map[string]any{"token": "abc123"}},
		{action: "updown_io.create_check", input: map[string]any{"token": "abc123"}},
		{action: "updown_io.delete_check", input: map[string]any{"token": "abc123"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newUpdownIoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-API-KEY") != "test-secret" {
					t.Errorf("missing auth header")
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: updown_ioTestCredentials, Input: tc.input,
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

func TestUpdownIoValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newUpdownIoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "updown_io.get_check", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "updown_io.update_check", Credentials: updown_ioTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "updown_io" + ".unknown", Credentials: updown_ioTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newUpdownIoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "updown_io.get_check", Credentials: updown_ioTestCredentials, Input: map[string]any{"token": "abc123"}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newUpdownIoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "updown_io.get_check", Credentials: updown_ioTestCredentials, Input: map[string]any{"token": "abc123"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
