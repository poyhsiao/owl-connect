package comms

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const wbiztoolTestCredentials = `{"apiKey":"test-secret","values":{"clientId":"42"}}`

func newWbiztoolTestExecutor(t *testing.T, handler http.HandlerFunc) *WbiztoolExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWbiztoolExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestWbiztoolActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "wbiztool.cancel_message", input: map[string]any{"msg_id": 1}},
		{action: "wbiztool.get_message_status", input: map[string]any{"msg_id": 1}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newWbiztoolTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				if body["api_key"] != "test-secret" || body["client_id"] != float64(42) {
					t.Errorf("missing auth body")
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: wbiztoolTestCredentials, Input: tc.input,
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

func TestWbiztoolValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWbiztoolTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wbiztool.cancel_message", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wbiztool.cancel_message", Credentials: wbiztoolTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wbiztool" + ".unknown", Credentials: wbiztoolTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newWbiztoolTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wbiztool.cancel_message", Credentials: wbiztoolTestCredentials, Input: map[string]any{"msg_id": 1}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newWbiztoolTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wbiztool.cancel_message", Credentials: wbiztoolTestCredentials, Input: map[string]any{"msg_id": 1}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
