package finance

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const stripeTestCredentials = `{"apiKey":"sk_test_secret"}`

func newStripeTestExecutor(t *testing.T, handler http.HandlerFunc) *stripeExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewStripeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestStripeActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantForm   string
		wantKey    string
	}{
		{action: "stripe.identify_account", wantMethod: http.MethodGet, wantPath: "/v1/account"},
		{action: "stripe.create_customer", input: map[string]any{"email": "ada@example.com"}, wantMethod: http.MethodPost, wantPath: "/v1/customers", wantForm: "email=ada%40example.com", wantKey: "customer"},
		{action: "stripe.update_customer", input: map[string]any{"customerId": "cus_1", "name": "Ada"}, wantMethod: http.MethodPost, wantPath: "/v1/customers/cus_1", wantForm: "name=Ada", wantKey: "customer"},
		{action: "stripe.get_customer", input: map[string]any{"customerId": "cus_1"}, wantMethod: http.MethodGet, wantPath: "/v1/customers/cus_1", wantKey: "customer"},
		{action: "stripe.list_customers", input: map[string]any{"limit": 10}, wantMethod: http.MethodGet, wantPath: "/v1/customers", wantKey: "customers"},
		{action: "stripe.search_customers", input: map[string]any{"query": "name:'Ada'"}, wantMethod: http.MethodGet, wantPath: "/v1/customers/search", wantKey: "customers"},
		{action: "stripe.delete_customer", input: map[string]any{"customerId": "cus_1"}, wantMethod: http.MethodDelete, wantPath: "/v1/customers/cus_1"},
		{action: "stripe.create_product", input: map[string]any{"name": "Widget"}, wantMethod: http.MethodPost, wantPath: "/v1/products", wantForm: "name=Widget", wantKey: "product"},
		{action: "stripe.update_product", input: map[string]any{"productId": "prod_1", "name": "Widget 2"}, wantMethod: http.MethodPost, wantPath: "/v1/products/prod_1", wantForm: "name=Widget+2", wantKey: "product"},
		{action: "stripe.get_product", input: map[string]any{"productId": "prod_1"}, wantMethod: http.MethodGet, wantPath: "/v1/products/prod_1", wantKey: "product"},
		{action: "stripe.list_products", wantMethod: http.MethodGet, wantPath: "/v1/products", wantKey: "products"},
		{action: "stripe.search_products", wantMethod: http.MethodGet, wantPath: "/v1/products/search", wantKey: "products"},
		{action: "stripe.delete_product", input: map[string]any{"productId": "prod_1"}, wantMethod: http.MethodDelete, wantPath: "/v1/products/prod_1"},
		{action: "stripe.create_price", input: map[string]any{"product": "prod_1", "unit_amount": 500, "currency": "usd"}, wantMethod: http.MethodPost, wantPath: "/v1/prices", wantKey: "price"},
		{action: "stripe.update_price", input: map[string]any{"priceId": "price_1", "nickname": "pro"}, wantMethod: http.MethodPost, wantPath: "/v1/prices/price_1", wantForm: "nickname=pro", wantKey: "price"},
		{action: "stripe.get_price", input: map[string]any{"priceId": "price_1"}, wantMethod: http.MethodGet, wantPath: "/v1/prices/price_1", wantKey: "price"},
		{action: "stripe.list_prices", wantMethod: http.MethodGet, wantPath: "/v1/prices", wantKey: "prices"},
		{action: "stripe.search_prices", wantMethod: http.MethodGet, wantPath: "/v1/prices/search", wantKey: "prices"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newStripeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.wantMethod || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.wantMethod, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer sk_test_secret" {
					t.Errorf("Authorization = %q", got)
				}
				if got := r.Header.Get("stripe-version"); got != stripeAPIVersion {
					t.Errorf("stripe-version = %q", got)
				}
				if tc.wantForm != "" {
					if err := r.ParseForm(); err != nil {
						t.Errorf("ParseForm: %v", err)
					}
					if got := r.Form.Encode(); got != tc.wantForm {
						t.Errorf("form = %q, want %q", got, tc.wantForm)
					}
				}
				if tc.wantMethod == http.MethodDelete {
					_, _ = w.Write([]byte(`{"deleted":true,"object":"customer","id":"cus_1"}`))
					return
				}
				_, _ = w.Write([]byte(`{"id":"cus_1","object":"customer","email":"ada@example.com"}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: stripeTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if tc.wantKey != "" {
				if _, ok := record[tc.wantKey]; !ok {
					t.Fatalf("output missing %s: %v", tc.wantKey, record)
				}
			}
			if tc.wantMethod == http.MethodDelete && record["deleted"] != true {
				t.Fatalf("deleted = %v", record["deleted"])
			}
		})
	}
}

func TestStripeValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newStripeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"sk_test_secret rejected"}}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stripe.identify_account", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stripe.create_price", Credentials: stripeTestCredentials, Input: map[string]any{"product": "prod_1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stripe.get_customer", Credentials: stripeTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stripe.identify_account", Credentials: stripeTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "sk_test_secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stripe.unknown", Credentials: stripeTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newStripeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"slow down"}}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stripe.identify_account", Credentials: stripeTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
