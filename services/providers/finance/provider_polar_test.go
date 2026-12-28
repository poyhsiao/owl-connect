package finance

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const polarTestCredentials = `{"apiKey":"polar-secret"}`

func newPolarTestExecutor(t *testing.T, handler http.HandlerFunc) *polarExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPolarExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPolarActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  string
		wrap   bool
	}{
		{"polar.list_organizations", map[string]any{"limit": float64(2)}, "/organizations/", "limit=2", false},
		{"polar.get_organization", map[string]any{"id": "org1"}, "/organizations/org1", "", true},
		{"polar.list_products", map[string]any{}, "/products/", "", false},
		{"polar.get_product", map[string]any{"id": "prod1"}, "/products/prod1", "", true},
		{"polar.list_customers", map[string]any{"email": "a@example.com"}, "/customers/", "email=a%40example.com", false},
		{"polar.get_customer", map[string]any{"id": "cus1"}, "/customers/cus1", "", true},
		{"polar.get_customer_by_external_id", map[string]any{"external_id": "ext1"}, "/customers/external/ext1", "", true},
		{"polar.get_customer_state", map[string]any{"id": "cus1"}, "/customers/cus1/state", "", true},
		{"polar.get_customer_state_by_external_id", map[string]any{"external_id": "ext1"}, "/customers/external/ext1/state", "", true},
		{"polar.list_orders", map[string]any{}, "/orders/", "", false},
		{"polar.get_order", map[string]any{"id": "ord1"}, "/orders/ord1", "", true},
		{"polar.list_subscriptions", map[string]any{}, "/subscriptions/", "", false},
		{"polar.get_subscription", map[string]any{"id": "sub1"}, "/subscriptions/sub1", "", true},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var path, query, auth string
			executor := newPolarTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				path, query, auth = r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization")
				if r.Method != http.MethodGet {
					t.Errorf("method = %s", r.Method)
				}
				_, _ = io.WriteString(w, `{"id":"x"}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: polarTestCredentials,
			})
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if path != tc.path || query != tc.query || auth != "Bearer polar-secret" {
				t.Fatalf("%s?%s auth=%q", path, query, auth)
			}
			if tc.wrap {
				if _, ok := out.(map[string]any)["payload"]; !ok {
					t.Fatalf("expected wrapped payload, got %#v", out)
				}
			}
		})
	}
}

func TestPolarValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newPolarTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"detail":"polar-secret rejected"}`)
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"polar.get_organization", map[string]any{}},
		{"polar.get_product", map[string]any{}},
		{"polar.get_customer", map[string]any{}},
		{"polar.get_customer_by_external_id", map[string]any{}},
		{"polar.get_order", map[string]any{}},
		{"polar.get_subscription", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: polarTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "polar.unknown", Credentials: polarTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	for _, credentials := range []string{"", "bad", `{}`, `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "polar.list_orders", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "polar.list_orders", Credentials: polarTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "polar-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPolarTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"detail":"slow down"}`)
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "polar.list_orders", Credentials: polarTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
