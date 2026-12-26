package finance

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const chargebeeTestCredentials = `{"apiKey":"test-key","site":"acme-test"}`

func chargebeeTestExecutor(t *testing.T, handler http.HandlerFunc) *chargebeeExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewChargebeeExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL + "/api/v2"

	return executor
}

func chargebeeExecute(executor *chargebeeExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestChargebeeActions(t *testing.T) {
	t.Parallel()
	var lastPath string
	var lastQuery url.Values
	var lastForm url.Values
	var lastMethod, lastAuth string
	executor := chargebeeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastQuery, lastMethod, lastAuth = r.URL.Path, r.URL.Query(), r.Method, r.Header.Get("authorization")
		if r.Method == http.MethodPost {
			_ = r.ParseForm()
			lastForm = r.PostForm
			_, _ = io.WriteString(w, `{"customer":{"id":"new-1","email":"a@example.com"}}`)
			return
		}
		switch r.URL.Path {
		case "/api/v2/customers":
			_, _ = io.WriteString(w, `{"list":[{"customer":{"id":"c1"}}],"next_offset":"offset-2"}`)
		case "/api/v2/customers/c1":
			_, _ = io.WriteString(w, `{"customer":{"id":"c1","email":"a@example.com"}}`)
		case "/api/v2/subscriptions":
			_, _ = io.WriteString(w, `{"list":[{"subscription":{"id":"s1"}}]}`)
		case "/api/v2/subscriptions/s1":
			_, _ = io.WriteString(w, `{"subscription":{"id":"s1"}}`)
		case "/api/v2/invoices":
			_, _ = io.WriteString(w, `{"list":[{"invoice":{"id":"i1"}}]}`)
		case "/api/v2/invoices/i1":
			_, _ = io.WriteString(w, `{"invoice":{"id":"i1"}}`)
		case "/api/v2/item_prices":
			_, _ = io.WriteString(w, `{"list":[{"item_price":{"id":"p1"}}]}`)
		case "/api/v2/item_prices/p1":
			_, _ = io.WriteString(w, `{"item_price":{"id":"p1"}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := chargebeeExecute(executor, "chargebee.list_customers", map[string]any{
		"limit":      float64(10),
		"email":      "a@example.com",
		"sortOrder":  "asc",
		"customerId": "c1",
	}, chargebeeTestCredentials)
	if err != nil {
		t.Fatalf("list_customers: %v", err)
	}
	if lastPath != "/api/v2/customers" || lastQuery.Get("limit") != "10" || lastQuery.Get("email[is]") != "a@example.com" || lastQuery.Get("sort_order") != "asc" || lastQuery.Get("customer_id[is]") != "c1" {
		t.Fatalf("path=%s query=%v", lastPath, lastQuery)
	}
	if lastAuth == "" {
		t.Fatal("missing authorization header")
	}
	result := out.(map[string]any)
	if len(result["customers"].([]any)) != 1 || result["nextOffset"] != "offset-2" {
		t.Fatalf("out = %#v", out)
	}

	if _, err := chargebeeExecute(executor, "chargebee.get_customer", map[string]any{"customerId": "c1"}, chargebeeTestCredentials); err != nil {
		t.Fatalf("get_customer: %v", err)
	}
	if lastPath != "/api/v2/customers/c1" {
		t.Fatalf("path = %q", lastPath)
	}

	if _, err := chargebeeExecute(executor, "chargebee.create_customer", map[string]any{
		"email":       "a@example.com",
		"firstName":   "Ada",
		"netTermDays": float64(30),
		"metadata":    map[string]any{"tier": "gold"},
	}, chargebeeTestCredentials); err != nil {
		t.Fatalf("create_customer: %v", err)
	}
	if lastMethod != http.MethodPost || lastForm.Get("email") != "a@example.com" || lastForm.Get("first_name") != "Ada" || lastForm.Get("net_term_days") != "30" || lastForm.Get("meta_data[tier]") != "gold" {
		t.Fatalf("method=%s form=%v", lastMethod, lastForm)
	}

	if _, err := chargebeeExecute(executor, "chargebee.list_subscriptions", map[string]any{}, chargebeeTestCredentials); err != nil {
		t.Fatalf("list_subscriptions: %v", err)
	}
	if _, err := chargebeeExecute(executor, "chargebee.get_subscription", map[string]any{"subscriptionId": "s1"}, chargebeeTestCredentials); err != nil {
		t.Fatalf("get_subscription: %v", err)
	}
	if _, err := chargebeeExecute(executor, "chargebee.list_invoices", map[string]any{}, chargebeeTestCredentials); err != nil {
		t.Fatalf("list_invoices: %v", err)
	}
	if _, err := chargebeeExecute(executor, "chargebee.get_invoice", map[string]any{"invoiceId": "i1"}, chargebeeTestCredentials); err != nil {
		t.Fatalf("get_invoice: %v", err)
	}
	out, err = chargebeeExecute(executor, "chargebee.list_item_prices", map[string]any{}, chargebeeTestCredentials)
	if err != nil {
		t.Fatalf("list_item_prices: %v", err)
	}
	if len(out.(map[string]any)["itemPrices"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}
	out, err = chargebeeExecute(executor, "chargebee.get_item_price", map[string]any{"itemPriceId": "p1"}, chargebeeTestCredentials)
	if err != nil {
		t.Fatalf("get_item_price: %v", err)
	}
	if out.(map[string]any)["itemPrice"].(map[string]any)["id"] != "p1" {
		t.Fatalf("out = %#v", out)
	}
}

func TestChargebeeInputErrors(t *testing.T) {
	t.Parallel()
	executor := chargebeeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"chargebee.get_customer", map[string]any{}},
		{"chargebee.get_subscription", map[string]any{"subscriptionId": "  "}},
		{"chargebee.get_invoice", map[string]any{}},
		{"chargebee.get_item_price", map[string]any{}},
		{"chargebee.list_customers", map[string]any{"limit": "ten"}},
		{"chargebee.create_customer", map[string]any{"netTermDays": "thirty"}},
	} {
		_, err := chargebeeExecute(executor, test.action, test.input, chargebeeTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := chargebeeExecute(executor, "chargebee.unknown", map[string]any{}, chargebeeTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestChargebeeUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"message":"denied"}`, "provider_error"},
		{http.StatusForbidden, `{"message":"forbidden"}`, "provider_error"},
		{http.StatusBadRequest, `{"message":"bad"}`, "provider_error"},
		{http.StatusInternalServerError, `{"message":"boom"}`, "provider_error"},
		{http.StatusOK, `{"list":"not-an-array"}`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
	}
	for _, test := range tests {
		executor := chargebeeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})

		_, err := chargebeeExecute(executor, "chargebee.list_customers", map[string]any{}, chargebeeTestCredentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestChargebeeExecutorRedactsAPIKeyInUpstreamError(t *testing.T) {
	t.Parallel()
	executor := chargebeeTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"invalid api key: test-key"}`)
	})

	_, err := chargebeeExecute(executor, "chargebee.list_customers", map[string]any{}, chargebeeTestCredentials)
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), "test-key") {
		t.Fatalf("apiKey leaked in error: %v", err)
	}
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestChargebeeProxyAuthorizesRawAPIKey(t *testing.T) {
	t.Parallel()
	name, value := NewChargebeeProxy().forward.Authorize("test-key")
	if name != "Authorization" || value != "Basic dGVzdC1rZXk6" {
		t.Fatalf("authorize = %s %q", name, value)
	}
}

func TestChargebeeCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := chargebeeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"key"}`, `{"apiKey":"key","site":"bad site!"}`} {
		_, err := chargebeeExecute(executor, "chargebee.list_customers", map[string]any{}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
