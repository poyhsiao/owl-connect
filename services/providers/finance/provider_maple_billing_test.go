package finance

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const mapleBillingCredentials = `{"apiKey":"measure-secret","companyId":"cmp_123"}`

func newMapleBillingTestExecutor(t *testing.T, handler http.HandlerFunc) *mapleBillingExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMapleBillingExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/api/v1"

	return executor
}

func TestMapleBillingActions(t *testing.T) {
	t.Parallel()

	var authorization, idempotencyKey string
	var calls []string
	var bodies = map[string]map[string]any{}
	executor := newMapleBillingTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		if key := r.Header.Get("Idempotency-Key"); key != "" {
			idempotencyKey = key
		}
		calls = append(calls, r.Method+" "+r.URL.Path)
		if r.Body != nil {
			body := map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&body)
			bodies[r.Method+" "+r.URL.Path] = body
		}
		_, _ = io.WriteString(w, `{"id":"x1","display_name":"Ada","results":[{"id":"x1"}],"pagination":{"limit":10}}`)
	})
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"maple_billing.create_customer", map[string]any{"email": "a@b.com", "idempotencyKey": "idem-1"}},
		{"maple_billing.update_customer", map[string]any{"customerId": "x1", "name": "Ada"}},
		{"maple_billing.find_customers", map[string]any{"pagination": map[string]any{"limit": 10}}},
		{"maple_billing.get_customer", map[string]any{"customerId": "x1"}},
		{"maple_billing.find_products", nil},
		{"maple_billing.get_product", map[string]any{"productId": "x1"}},
		{"maple_billing.find_product_pricing", nil},
		{"maple_billing.get_product_pricing", map[string]any{"productPricingId": "x1"}},
		{"maple_billing.find_subscriptions", nil},
		{"maple_billing.get_subscription", map[string]any{"subscriptionId": "x1"}},
		{"maple_billing.create_checkout_session", map[string]any{"customerId": "x1", "configItems": []any{map[string]any{"id": "i1"}}}},
		{"maple_billing.get_checkout_session", map[string]any{"checkoutSessionId": "x1"}},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: mapleBillingCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if out == nil {
			t.Fatalf("%s: nil output", tc.action)
		}
	}
	if authorization != "Bearer measure-secret" || idempotencyKey != "idem-1" {
		t.Fatalf("authorization=%q idempotencyKey=%q", authorization, idempotencyKey)
	}
	if calls[0] != "POST /api/v1/companies/cmp_123/customers" {
		t.Fatalf("create customer call = %q", calls[0])
	}
	if bodies["POST /api/v1/companies/cmp_123/customers"]["email"] != "a@b.com" {
		t.Fatalf("customer body = %#v", bodies["POST /api/v1/companies/cmp_123/customers"])
	}
	if bodies["POST /api/v1/companies/cmp_123/checkout"]["customer_id"] != "x1" {
		t.Fatalf("checkout body = %#v", bodies["POST /api/v1/companies/cmp_123/checkout"])
	}
}

func TestMapleBillingValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newMapleBillingTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	})
	for _, request := range []contract.ExecuteRequest{
		{ActionID: "maple_billing.get_customer"},
		{ActionID: "maple_billing.update_customer", Input: map[string]any{"customerId": "x1"}},
		{ActionID: "maple_billing.create_checkout_session", Input: map[string]any{"customerId": "x1"}},
	} {
		request.Credentials = mapleBillingCredentials
		_, err := executor.Execute(context.Background(), request)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "maple_billing.unknown", Credentials: mapleBillingCredentials})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
	for _, credentials := range []string{`{"apiKey":"measure-secret"}`, `{"apiKey":"measure-secret","companyId":"bad"}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "maple_billing.find_customers", Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestMapleBillingUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"bad request", http.StatusBadRequest, `{"message":"invalid"}`, "invalid_input", http.StatusUnprocessableEntity},
		{"not found", http.StatusNotFound, `{"message":"missing"}`, "invalid_input", http.StatusUnprocessableEntity},
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow"}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"message":"Bearer measure-secret rejected"}`, "provider_error", http.StatusBadGateway},
		{"server", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newMapleBillingTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "maple_billing.get_customer", Input: map[string]any{"customerId": "x1"}, Credentials: mapleBillingCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
			if strings.Contains(err.Error(), "measure-secret") {
				t.Fatalf("credential leaked in error: %v", err)
			}
		})
	}
}
