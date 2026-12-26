package finance

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const rechargeTestCredentials = `{"apiKey":"recharge-secret"}`

func newRechargeTestExecutor(t *testing.T, handler http.HandlerFunc) *rechargeExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRechargeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestRechargeActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		key    string
		list   bool
	}{
		{"recharge.list_customers", map[string]any{"limit": 5}, "/customers", "customers", true},
		{"recharge.get_customer", map[string]any{"id": "c1"}, "/customers/c1", "customer", false},
		{"recharge.list_subscriptions", nil, "/subscriptions", "subscriptions", true},
		{"recharge.get_subscription", map[string]any{"id": "s1"}, "/subscriptions/s1", "subscription", false},
		{"recharge.list_orders", nil, "/orders", "orders", true},
		{"recharge.get_order", map[string]any{"id": "o1"}, "/orders/o1", "order", false},
		{"recharge.list_charges", nil, "/charges", "charges", true},
		{"recharge.get_charge", map[string]any{"id": "ch1"}, "/charges/ch1", "charge", false},
		{"recharge.list_products", nil, "/products", "products", true},
		{"recharge.get_product", map[string]any{"id": "p1"}, "/products/p1", "product", false},
	}

	for _, tc := range cases {
		executor := newRechargeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != tc.path {
				t.Errorf("%s: path = %q, want %q", tc.action, r.URL.Path, tc.path)
			}
			if r.Header.Get("x-recharge-access-token") != "recharge-secret" || r.Header.Get("x-recharge-version") != "2021-11" {
				t.Errorf("%s: missing recharge headers", tc.action)
			}
			if tc.action == "recharge.list_customers" && r.URL.Query().Get("limit") != "5" {
				t.Errorf("limit = %q", r.URL.Query().Get("limit"))
			}
			w.Header().Set("content-type", "application/json")
			if tc.list {
				_, _ = w.Write([]byte(`{"customers":[{"id":1}],"subscriptions":[{"id":1}],"orders":[{"id":1}],"charges":[{"id":1}],"products":[{"id":1}],"next_cursor":"n1","previous_cursor":null}`))
			} else {
				_, _ = w.Write([]byte(`{"customer":{"id":1},"subscription":{"id":1},"order":{"id":1},"charge":{"id":1},"product":{"id":1}}`))
			}
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: rechargeTestCredentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		record, ok := out.(map[string]any)
		if !ok {
			t.Fatalf("%s: unexpected output %#v", tc.action, out)
		}
		if _, ok := record[tc.key]; !ok {
			t.Fatalf("%s: missing %s in %#v", tc.action, tc.key, out)
		}
	}
}

func TestRechargeValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRechargeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid recharge-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "recharge.list_customers", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "recharge.get_customer", Credentials: rechargeTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "recharge.list_customers", Credentials: rechargeTestCredentials})
	if err == nil || strings.Contains(err.Error(), "recharge-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "recharge.unknown", Credentials: rechargeTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
