package knowledge

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const zhiliaobiaoxunTestCredentials = `{"apiKey":"test-secret"}`

func newZhiliaobiaoxunTestExecutor(t *testing.T, handler http.HandlerFunc) *ZhiliaobiaoxunExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewZhiliaoBiaoxunExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestZhiliaobiaoxunActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "zhiliaobiaoxun.get_account_balance", input: map[string]any{}},
		{action: "zhiliaobiaoxun.get_bid_detail", input: map[string]any{}},
		{action: "zhiliaobiaoxun.get_bid_timeline", input: map[string]any{}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newZhiliaobiaoxunTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-API-Key") != "test-secret" {
					t.Errorf("missing auth header")
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: zhiliaobiaoxunTestCredentials, Input: tc.input,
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

func TestZhiliaobiaoxunValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newZhiliaobiaoxunTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zhiliaobiaoxun.get_account_balance", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zhiliaobiaoxun.search_bids", Credentials: zhiliaobiaoxunTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zhiliaobiaoxun" + ".unknown", Credentials: zhiliaobiaoxunTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newZhiliaobiaoxunTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zhiliaobiaoxun.get_account_balance", Credentials: zhiliaobiaoxunTestCredentials, Input: map[string]any{}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newZhiliaobiaoxunTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zhiliaobiaoxun.get_account_balance", Credentials: zhiliaobiaoxunTestCredentials, Input: map[string]any{}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
