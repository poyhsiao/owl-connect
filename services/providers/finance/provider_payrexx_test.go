package finance

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const payrexxTestCredentials = `{"apiKey":"payrexx-secret","instance":"demo"}`

func newPayrexxTestExecutor(t *testing.T, handler http.HandlerFunc) *payrexxExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPayrexxExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPayrexxActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action, method, path string
		input                map[string]any
		body                 string
		key                  string
	}{
		{"payrexx.list_payment_providers", http.MethodGet, "/PaymentProvider/?instance=demo", nil, "", "paymentProviders"},
		{"payrexx.list_transactions", http.MethodGet, "/Transaction/?instance=demo", map[string]any{"limit": 10, "filterMyTransactionsOnly": true}, "limit=10", "transactions"},
		{"payrexx.get_transaction", http.MethodGet, "/Transaction/7/?instance=demo", map[string]any{"id": 7}, "", "transaction"},
		{"payrexx.get_gateway", http.MethodGet, "/Gateway/7/?instance=demo", map[string]any{"id": 7}, "", "gateway"},
		{"payrexx.create_gateway", http.MethodPost, "/Gateway/?instance=demo", map[string]any{"amount": 1000, "currency": "chf", "preAuthorization": true}, "amount=1000", "gateway"},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newPayrexxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), tc.method, tc.path)
				}
				if got := r.Header.Get("X-API-KEY"); got != "payrexx-secret" {
					t.Errorf("api key = %q", got)
				}
				if tc.body != "" {
					body := make([]byte, r.ContentLength)
					_, _ = r.Body.Read(body)
					if !strings.Contains(string(body), tc.body) {
						t.Errorf("body = %q, want substring %q", body, tc.body)
					}
				}
				_, _ = w.Write([]byte(`{"status":"success","data":{"paymentProviders":[],"transactions":[],"transaction":{"id":7},"gateway":{"id":7}}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: payrexxTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any)[tc.key]; !ok {
				t.Fatalf("output = %v, want key %q", out, tc.key)
			}
		})
	}
}

func TestPayrexxValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newPayrexxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"payrexx-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "payrexx.list_payment_providers", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "payrexx.get_gateway", Credentials: payrexxTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "payrexx.list_payment_providers", Credentials: payrexxTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "payrexx-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "payrexx.unknown", Credentials: payrexxTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
