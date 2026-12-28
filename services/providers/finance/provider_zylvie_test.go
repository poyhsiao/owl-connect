package finance

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const zylvieTestCredentials = `{"apiKey":"test-secret"}`

func newZylvieTestExecutor(t *testing.T, handler http.HandlerFunc) *ZylvieExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewZylvieExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestZylvieActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "zylvie.get_current_user", input: map[string]any{}},
		{action: "zylvie.list_coupons", input: map[string]any{}},
		{action: "zylvie.create_coupon", input: map[string]any{"amount": 1, "code": "sample", "type": "sample"}},
		{action: "zylvie.create_product", input: map[string]any{"currency": "sample", "display": "sample", "price": 1, "pricingModel": "sample", "title": "sample", "url": "sample"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newZylvieTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer test-secret" {
					t.Errorf("missing auth header")
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: zylvieTestCredentials, Input: tc.input,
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

func TestZylvieValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newZylvieTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zylvie.get_current_user", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zylvie.create_coupon", Credentials: zylvieTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zylvie" + ".unknown", Credentials: zylvieTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newZylvieTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zylvie.get_current_user", Credentials: zylvieTestCredentials, Input: map[string]any{}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newZylvieTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zylvie.get_current_user", Credentials: zylvieTestCredentials, Input: map[string]any{}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
