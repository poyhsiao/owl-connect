package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const printifyTestCredentials = `{"apiKey":"printify-secret"}`

func newPrintifyTestExecutor(t *testing.T, handler http.HandlerFunc) *printifyExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPrintifyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPrintifyActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  string
	}{
		{"printify.list_shops", map[string]any{}, "/shops.json", ""},
		{"printify.list_products", map[string]any{"shopId": 12, "page": 2, "limit": 5}, "/shops/12/products.json", "limit=5&page=2"},
		{"printify.get_product", map[string]any{"shopId": 12, "productId": "p/1"}, "/shops/12/products/p%2F1.json", ""},
		{"printify.list_orders", map[string]any{"shopId": 12, "status": "pending", "sku": "SKU1"}, "/shops/12/orders.json", "sku=SKU1&status=pending"},
		{"printify.get_order", map[string]any{"shopId": 12, "orderId": "o1"}, "/shops/12/orders/o1.json", ""},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newPrintifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != http.MethodGet || r.URL.EscapedPath() != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("%s %s?%s, want GET %s?%s", r.Method, r.URL.EscapedPath(), r.URL.RawQuery, tc.path, tc.query)
				}
				if r.Header.Get("Authorization") != "Bearer printify-secret" {
					t.Error("missing Bearer auth")
				}
				w.Header().Set("Content-Type", "application/json")
				if tc.action == "printify.list_shops" {
					_, _ = w.Write([]byte(`[]`))
					return
				}
				_, _ = w.Write([]byte(`{"data":[],"current_page":1,"last_page":1,"total":0}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: printifyTestCredentials,
			})
			if err != nil || !called || out == nil {
				t.Fatalf("Execute: out=%v err=%v called=%v", out, err, called)
			}
		})
	}
}

func TestPrintifyValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPrintifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"printify-secret rejected"}`))
	})
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"printify.list_products", map[string]any{"shopId": 0}},
		{"printify.get_order", map[string]any{"shopId": 1}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: printifyTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "printify.list_shops", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "printify.list_shops", Credentials: printifyTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "printify-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "printify.unknown", Credentials: printifyTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
	limited := newPrintifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "printify.list_shops", Credentials: printifyTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
