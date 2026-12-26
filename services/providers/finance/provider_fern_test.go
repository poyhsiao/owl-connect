package finance

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func fernTestExecutor(t *testing.T, handler http.HandlerFunc) *fernExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFernExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func fernExecute(executor *fernExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFernExecutorActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  map[string]string
	}{
		{"fern.list_customers", map[string]any{"pageSize": 10, "organizationId": "o1"}, "/customers", map[string]string{"pageSize": "10", "organizationId": "o1"}},
		{"fern.get_customer", map[string]any{"customerId": "c/1", "includeVerification": true}, "/customers/c%2F1", map[string]string{"includeVerification": "true"}},
		{"fern.list_payment_accounts", map[string]any{"customerId": "c1"}, "/payment-accounts", map[string]string{"customerId": "c1"}},
		{"fern.get_payment_account", map[string]any{"paymentAccountId": "pa1"}, "/payment-accounts/pa1", nil},
		{"fern.get_exchange_rate", map[string]any{"sourceCurrency": "USD", "destinationCurrency": "EUR"}, "/exchange-rates", map[string]string{"sourceCurrency": "USD", "destinationCurrency": "EUR"}},
		{"fern.list_transactions", map[string]any{"pageToken": "tok", "paymentAccountId": "pa1"}, "/transactions", map[string]string{"pageToken": "tok", "paymentAccountId": "pa1"}},
		{"fern.get_transaction", map[string]any{"transactionId": "tx1"}, "/transactions/tx1", nil},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var method, path, auth string
			var query url.Values
			executor := fernTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				method, path, auth, query = r.Method, r.URL.EscapedPath(), r.Header.Get("Authorization"), r.URL.Query()
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})

			out, err := fernExecute(executor, tc.action, tc.input, `{"apiKey":"secret"}`)
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if method != http.MethodGet || path != tc.path || auth != "Bearer secret" {
				t.Fatalf("request = %s %s auth=%q", method, path, auth)
			}
			for key, want := range tc.query {
				if got := query.Get(key); got != want {
					t.Fatalf("query %s = %q, want %q", key, got, want)
				}
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestFernExecutorInputValidation(t *testing.T) {
	t.Parallel()

	executor := fernTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("upstream must not be called")
	})
	cases := []struct {
		action string
		input  map[string]any
		code   string
	}{
		{"fern.unknown", nil, contract.ErrActionNotFound.Code},
		{"fern.get_customer", nil, contract.ErrInvalidInput.Code},
		{"fern.get_payment_account", nil, contract.ErrInvalidInput.Code},
		{"fern.get_transaction", nil, contract.ErrInvalidInput.Code},
		{"fern.get_customer", map[string]any{"customerId": "c1", "includeVerification": "true"}, contract.ErrInvalidInput.Code},
		{"fern.list_customers", map[string]any{"pageSize": "10"}, contract.ErrInvalidInput.Code},
	}
	for _, tc := range cases {
		_, err := fernExecute(executor, tc.action, tc.input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, tc.code)
	}
}

func TestFernExecutorCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := fernTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad secret"}`))
	})
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err := fernExecute(executor, "fern.list_customers", nil, credentials)
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err := fernExecute(executor, "fern.list_customers", nil, `{"apiKey":"secret"}`)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	rateLimited := fernTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"detail":"slow down"}`))
	})
	_, err = fernExecute(rateLimited, "fern.list_customers", nil, `{"apiKey":"secret"}`)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
