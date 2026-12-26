package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const ninjapearTestCredentials = `{"apiKey":"ninjapear-secret"}`

func newNinjapearTestExecutor(t *testing.T, handler http.HandlerFunc) *ninjapearExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNinjapearExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestNinjapearActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  string
		output string
	}{
		{"ninjapear.get_credit_balance", nil, "/api/v1/meta/credit-balance", "", `{"credit_balance":10}`},
		{"ninjapear.check_disposable_email", map[string]any{"email": "a@b.com"}, "/api/v1/contact/disposable-email", "email=a%40b.com", `{"disposable":false}`},
		{"ninjapear.lookup_company_website", map[string]any{"company_name": "Acme", "country_code": "US"}, "/api/v1/company/website", "company_name=Acme&country_code=US", `{"website":"acme.com"}`},
		{"ninjapear.get_company_details", map[string]any{"website": "acme.com", "include_employee_count": true}, "/api/v1/company/details", "include_employee_count=true&website=acme.com", `{"name":"Acme"}`},
		{"ninjapear.get_employee_count", map[string]any{"website": "acme.com"}, "/api/v1/company/employee-count", "website=acme.com", `{"employee_count":50}`},
		{"ninjapear.list_customers", map[string]any{"website": "acme.com", "page_size": 10, "quality_filter": true}, "/api/v1/customer/listing", "page_size=10&quality_filter=true&website=acme.com", `{"customers":[]}`},
		{"ninjapear.list_competitors", map[string]any{"website": "acme.com"}, "/api/v1/competitor/listing", "website=acme.com", `{"competitors":[]}`},
		{"ninjapear.list_products", map[string]any{"website": "acme.com"}, "/api/v1/product/listing", "website=acme.com", `{"products":[]}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newNinjapearTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != http.MethodGet || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("%s %s?%s, want GET %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.path, tc.query)
				}
				if r.Header.Get("Authorization") != "Bearer ninjapear-secret" {
					t.Errorf("missing bearer auth")
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.output))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: ninjapearTestCredentials,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called || out == nil {
				t.Fatal("upstream not called or nil output")
			}
		})
	}
}

func TestNinjapearValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newNinjapearTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"ninjapear-secret rejected"}`))
	})

	invalid := []struct {
		action string
		input  map[string]any
	}{
		{"ninjapear.check_disposable_email", map[string]any{}},
		{"ninjapear.lookup_company_website", map[string]any{}},
		{"ninjapear.get_company_details", map[string]any{}},
		{"ninjapear.list_customers", map[string]any{}},
	}
	for _, tc := range invalid {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: ninjapearTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ninjapear.get_credit_balance", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ninjapear.get_credit_balance", Credentials: ninjapearTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "ninjapear-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ninjapear.unknown", Credentials: ninjapearTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newNinjapearTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ninjapear.get_credit_balance", Credentials: ninjapearTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
