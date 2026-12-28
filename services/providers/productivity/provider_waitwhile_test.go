package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const waitwhileTestCredentials = `{"apiKey":"test-secret"}`

func newWaitwhileTestExecutor(t *testing.T, handler http.HandlerFunc) *WaitwhileExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWaitwhileExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestWaitwhileActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "waitwhile.get_customer", input: map[string]any{"customer": map[string]any{"name": "sample"}, "customerId": "c1"}},
		{action: "waitwhile.list_customers", input: map[string]any{"customer": map[string]any{"name": "sample"}, "customerId": "c1"}},
		{action: "waitwhile.create_customer", input: map[string]any{"customer": map[string]any{"name": "sample"}, "customerId": "c1"}},
		{action: "waitwhile.delete_customer", input: map[string]any{"customer": map[string]any{"name": "sample"}, "customerId": "c1"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newWaitwhileTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("apikey") != "test-secret" {
					t.Errorf("missing auth header")
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: waitwhileTestCredentials, Input: tc.input,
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

func TestWaitwhileValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWaitwhileTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "waitwhile.get_customer", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "waitwhile.delete_customer", Credentials: waitwhileTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "waitwhile" + ".unknown", Credentials: waitwhileTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newWaitwhileTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "waitwhile.get_customer", Credentials: waitwhileTestCredentials, Input: map[string]any{"customer": map[string]any{"name": "sample"}, "customerId": "c1"}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newWaitwhileTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "waitwhile.get_customer", Credentials: waitwhileTestCredentials, Input: map[string]any{"customer": map[string]any{"name": "sample"}, "customerId": "c1"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
