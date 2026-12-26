package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const paystackTestCredentials = `{"apiKey":"paystack-secret"}`

func newPaystackTestExecutor(t *testing.T, handler http.HandlerFunc) *paystackExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPaystackExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPaystackActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		action   string
		input    map[string]any
		method   string
		wantPath string
		wantKey  string
	}{
		{"list customers", "paystack.list_customers", map[string]any{"page": 2, "perPage": 10}, http.MethodGet, "/customer", "page=2"},
		{"create customer", "paystack.create_customer", map[string]any{"email": "a@b.com"}, http.MethodPost, "/customer", "a@b.com"},
		{"get customer", "paystack.get_customer", map[string]any{"email_or_code": "CUS_1"}, http.MethodGet, "/customer/CUS_1", ""},
		{"update customer", "paystack.update_customer", map[string]any{"code": "CUS_1", "email": "a@b.com", "phone": "123"}, http.MethodPut, "/customer/CUS_1", "123"},
		{"initialize transaction", "paystack.initialize_transaction", map[string]any{"email": "a@b.com", "amount": 500}, http.MethodPost, "/transaction/initialize", "500"},
		{"list transactions", "paystack.list_transactions", map[string]any{"status": "success"}, http.MethodGet, "/transaction", "status=success"},
		{"get transaction", "paystack.get_transaction", map[string]any{"id": "42"}, http.MethodGet, "/transaction/42", ""},
		{"verify transaction", "paystack.verify_transaction", map[string]any{"reference": "ref-1"}, http.MethodGet, "/transaction/verify/ref-1", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newPaystackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer paystack-secret" {
					t.Errorf("authorization = %q", got)
				}
				body, _ := json.Marshal(map[string]any{"status": true, "data": map[string]any{"id": 1}, "meta": map[string]any{"total": 1}})
				_, _ = w.Write(body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: paystackTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) error = %v", tc.action, err)
			}
		})
	}
}

func TestPaystackValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPaystackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"bad request paystack-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "paystack.list_customers", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "paystack.create_customer", Credentials: paystackTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "paystack.unknown", Credentials: paystackTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "paystack.list_customers", Credentials: paystackTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if strings.Contains(err.Error(), "paystack-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPaystackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "paystack.list_customers", Credentials: paystackTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
