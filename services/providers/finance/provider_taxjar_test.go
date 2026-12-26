package finance

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const taxjarTestCredentials = `{"apiKey":"tj-secret"}`

func newTaxjarTestExecutor(t *testing.T, handler http.HandlerFunc) *taxjarExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTaxjarExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTaxjarActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action   string
		input    map[string]any
		method   string
		wantPath string
		response string
	}{
		{action: "taxjar.show_tax_rates_for_location", input: map[string]any{"zip": "94025"}, method: http.MethodGet, wantPath: "/rates/94025", response: `{"rate":{"zip":"94025"}}`},
		{action: "taxjar.list_tax_categories", method: http.MethodGet, wantPath: "/categories", response: `{"categories":[]}`},
		{action: "taxjar.list_nexus_regions", method: http.MethodGet, wantPath: "/nexus/regions", response: `{"regions":[]}`},
		{action: "taxjar.summarize_tax_rates_for_all_regions", method: http.MethodGet, wantPath: "/summary_rates", response: `{"summary_rates":[]}`},
		{action: "taxjar.list_customers", method: http.MethodGet, wantPath: "/customers", response: `{"customers":[]}`},
		{action: "taxjar.show_customer", input: map[string]any{"customer_id": "c1"}, method: http.MethodGet, wantPath: "/customers/c1", response: `{"customer":{"customer_id":"c1"}}`},
		{action: "taxjar.create_customer", method: http.MethodPost, wantPath: "/customers", response: `{"customer":{"customer_id":"c1"}}`},
		{action: "taxjar.update_customer", input: map[string]any{"customer_id": "c1"}, method: http.MethodPut, wantPath: "/customers/c1", response: `{"customer":{"customer_id":"c1"}}`},
		{action: "taxjar.delete_customer", input: map[string]any{"customer_id": "c1"}, method: http.MethodDelete, wantPath: "/customers/c1", response: `{}`},
		{action: "taxjar.list_order_transactions", input: map[string]any{"from_transaction_date": "2026-01-01", "to_transaction_date": "2026-02-01"}, method: http.MethodGet, wantPath: "/transactions/orders?from_transaction_date=2026-01-01&to_transaction_date=2026-02-01", response: `{"orders":[]}`},
		{action: "taxjar.show_order_transaction", input: map[string]any{"transaction_id": "o1"}, method: http.MethodGet, wantPath: "/transactions/orders/o1", response: `{"order":{"transaction_id":"o1"}}`},
		{action: "taxjar.create_order_transaction", method: http.MethodPost, wantPath: "/transactions/orders", response: `{"order":{"transaction_id":"o1"}}`},
		{action: "taxjar.update_order_transaction", input: map[string]any{"transaction_id": "o1"}, method: http.MethodPut, wantPath: "/transactions/orders/o1", response: `{"order":{"transaction_id":"o1"}}`},
		{action: "taxjar.delete_order_transaction", input: map[string]any{"transaction_id": "o1"}, method: http.MethodDelete, wantPath: "/transactions/orders/o1", response: `{}`},
		{action: "taxjar.list_refund_transactions", input: map[string]any{"from_transaction_date": "2026-01-01", "to_transaction_date": "2026-02-01"}, method: http.MethodGet, wantPath: "/transactions/refunds?from_transaction_date=2026-01-01&to_transaction_date=2026-02-01", response: `{"refunds":[]}`},
		{action: "taxjar.show_refund_transaction", input: map[string]any{"transaction_id": "r1"}, method: http.MethodGet, wantPath: "/transactions/refunds/r1", response: `{"refund":{"transaction_id":"r1"}}`},
		{action: "taxjar.create_refund_transaction", method: http.MethodPost, wantPath: "/transactions/refunds", response: `{"refund":{"transaction_id":"r1"}}`},
		{action: "taxjar.update_refund_transaction", input: map[string]any{"transaction_id": "r1"}, method: http.MethodPut, wantPath: "/transactions/refunds/r1", response: `{"refund":{"transaction_id":"r1"}}`},
		{action: "taxjar.delete_refund_transaction", input: map[string]any{"transaction_id": "r1"}, method: http.MethodDelete, wantPath: "/transactions/refunds/r1", response: `{}`},
		{action: "taxjar.calculate_sales_tax_for_order", method: http.MethodPost, wantPath: "/taxes", response: `{"tax":{"amount_to_collect":1}}`},
		{action: "taxjar.validate_vat_number", input: map[string]any{"vat_number": "DE123"}, method: http.MethodGet, wantPath: "/validation?vat=DE123", response: `{"valid":true}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTaxjarTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.RequestURI() != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), tc.method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer tj-secret" {
					t.Errorf("authorization = %q", got)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: taxjarTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestTaxjarValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newTaxjarTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"tj-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "taxjar.list_tax_categories", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "taxjar.show_customer", Credentials: taxjarTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "taxjar.list_order_transactions", Credentials: taxjarTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "taxjar.list_tax_categories", Credentials: taxjarTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tj-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "taxjar.unknown", Credentials: taxjarTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
