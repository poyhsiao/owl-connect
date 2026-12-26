package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const zerobounceTestCredentials = `{"apiKey":"test-secret"}`

func newZerobounceTestExecutor(t *testing.T, handler http.HandlerFunc) *ZerobounceExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewZeroBounceExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestZerobounceActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "zerobounce.create_filter_rule", input: map[string]any{"rule": "sample", "target": "sample", "value": "sample"}},
		{action: "zerobounce.get_activity_data", input: map[string]any{"email": "sample"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newZerobounceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("api_key") != "test-secret" {
					t.Errorf("missing auth query")
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: zerobounceTestCredentials, Input: tc.input,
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

func TestZerobounceValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newZerobounceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zerobounce.create_filter_rule", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zerobounce.create_filter_rule", Credentials: zerobounceTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zerobounce" + ".unknown", Credentials: zerobounceTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newZerobounceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zerobounce.create_filter_rule", Credentials: zerobounceTestCredentials, Input: map[string]any{"rule": "sample", "target": "sample", "value": "sample"}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newZerobounceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zerobounce.create_filter_rule", Credentials: zerobounceTestCredentials, Input: map[string]any{"rule": "sample", "target": "sample", "value": "sample"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
