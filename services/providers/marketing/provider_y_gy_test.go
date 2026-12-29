package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const y_gyTestCredentials = `{"apiKey":"test-secret"}`

func newYGyTestExecutor(t *testing.T, handler http.HandlerFunc) *YGyExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewYGyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestYGyActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "y_gy.get_link", input: map[string]any{"id": "sample"}},
		{action: "y_gy.list_links", input: map[string]any{}},
		{action: "y_gy.create_link", input: map[string]any{"destination_url": "sample"}},
		{action: "y_gy.delete_link", input: map[string]any{"id": "sample"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newYGyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("api-key") != "test-secret" {
					t.Errorf("missing auth header")
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: y_gyTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) failed: %v", tc.action, err)
			}
			record, ok := result.(map[string]any)
			if tc.action == "y_gy.delete_link" {
				if !ok || record["deleted"] != true || record["id"] != "sample" {
					t.Fatalf("Execute(%s) = %#v", tc.action, result)
				}
			} else if !ok || record["ok"] != true {
				t.Fatalf("Execute(%s) = %#v", tc.action, result)
			}
		})
	}
}

func TestYGyValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newYGyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "y_gy.get_link", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "y_gy.create_link", Credentials: y_gyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "y_gy" + ".unknown", Credentials: y_gyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newYGyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "y_gy.get_link", Credentials: y_gyTestCredentials, Input: map[string]any{"id": "sample"}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newYGyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "y_gy.get_link", Credentials: y_gyTestCredentials, Input: map[string]any{"id": "sample"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
