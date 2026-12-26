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

const chargifyTestCredentials = `{"apiKey":"test-key","siteUrl":"https://acme.chargify.com"}`

func chargifyTestExecutor(t *testing.T, handler http.HandlerFunc) *chargifyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewChargifyExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor
}

func chargifyExecute(executor *chargifyExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestChargifyActions(t *testing.T) {
	t.Parallel()
	var lastPath, lastAuth string
	var lastQuery url.Values
	executor := chargifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastQuery, lastAuth = r.URL.Path, r.URL.Query(), r.Header.Get("authorization")
		switch r.URL.Path {
		case "/customers.json":
			_, _ = io.WriteString(w, `[{"customer":{"id":1,"first_name":"Ada","email":"a@example.com"}}]`)
		case "/customers/1.json":
			_, _ = io.WriteString(w, `{"customer":{"id":1,"first_name":"Ada","reference":"ref"}}`)
		case "/products.json":
			_, _ = io.WriteString(w, `[{"product":{"id":2,"name":"Plan","price_in_cents":1000}}]`)
		case "/products/2.json":
			_, _ = io.WriteString(w, `{"product":{"id":2,"name":"Plan","handle":"plan"}}`)
		case "/subscriptions.json":
			_, _ = io.WriteString(w, `[{"subscription":{"id":3,"state":"active","customer":{"id":1},"product":{"id":2}}}]`)
		case "/subscriptions/3.json":
			_, _ = io.WriteString(w, `{"subscription":{"id":3,"state":"active","currency":"USD"}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := chargifyExecute(executor, "chargify.list_customers", map[string]any{
		"page":      float64(2),
		"perPage":   float64(1),
		"query":     "ada",
		"direction": "desc",
	}, chargifyTestCredentials)
	if err != nil {
		t.Fatalf("list_customers: %v", err)
	}
	if lastPath != "/customers.json" || !strings.HasPrefix(lastAuth, "Basic ") || lastQuery.Get("page") != "2" || lastQuery.Get("per_page") != "1" || lastQuery.Get("q") != "ada" || lastQuery.Get("direction") != "desc" {
		t.Fatalf("path=%s auth=%s query=%v", lastPath, lastAuth, lastQuery)
	}
	result := out.(map[string]any)
	if result["page"] != 2 || result["hasMore"] != true || len(result["customers"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}

	out, err = chargifyExecute(executor, "chargify.get_customer", map[string]any{"customerId": float64(1)}, chargifyTestCredentials)
	if err != nil {
		t.Fatalf("get_customer: %v", err)
	}
	if lastPath != "/customers/1.json" || out.(map[string]any)["customer"].(map[string]any)["reference"] != "ref" {
		t.Fatalf("path=%s out=%#v", lastPath, out)
	}

	if _, err := chargifyExecute(executor, "chargify.list_products", map[string]any{"includeArchived": true}, chargifyTestCredentials); err != nil {
		t.Fatalf("list_products: %v", err)
	}
	if lastQuery.Get("include_archived") != "true" {
		t.Fatalf("query = %v", lastQuery)
	}
	if _, err := chargifyExecute(executor, "chargify.get_product", map[string]any{"productId": float64(2)}, chargifyTestCredentials); err != nil {
		t.Fatalf("get_product: %v", err)
	}

	out, err = chargifyExecute(executor, "chargify.list_subscriptions", map[string]any{
		"productId": float64(2),
		"state":     "active",
	}, chargifyTestCredentials)
	if err != nil {
		t.Fatalf("list_subscriptions: %v", err)
	}
	if lastQuery.Get("product") != "2" || lastQuery.Get("state") != "active" {
		t.Fatalf("query = %v", lastQuery)
	}
	subscription := out.(map[string]any)["subscriptions"].([]any)[0].(map[string]any)
	if subscription["customerId"] != float64(1) || subscription["productId"] != float64(2) {
		t.Fatalf("subscription = %#v", subscription)
	}

	out, err = chargifyExecute(executor, "chargify.get_subscription", map[string]any{"subscriptionId": float64(3)}, chargifyTestCredentials)
	if err != nil {
		t.Fatalf("get_subscription: %v", err)
	}
	if out.(map[string]any)["subscription"].(map[string]any)["currency"] != "USD" {
		t.Fatalf("out = %#v", out)
	}
}

func TestChargifyInputErrors(t *testing.T) {
	t.Parallel()
	executor := chargifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"chargify.get_customer", map[string]any{}},
		{"chargify.get_product", map[string]any{"productId": "x"}},
		{"chargify.get_subscription", map[string]any{}},
		{"chargify.list_customers", map[string]any{"perPage": "ten"}},
	} {
		_, err := chargifyExecute(executor, test.action, test.input, chargifyTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := chargifyExecute(executor, "chargify.unknown", map[string]any{}, chargifyTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestChargifyUpstreamErrors(t *testing.T) {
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
		{http.StatusOK, `not json`, "provider_error"},
	}
	for _, test := range tests {
		executor := chargifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})

		_, err := chargifyExecute(executor, "chargify.list_customers", map[string]any{}, chargifyTestCredentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestChargifyCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := chargifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{
		"",
		"not-json",
		`{}`,
		`{"apiKey":"key"}`,
		`{"apiKey":"key","siteUrl":"http://acme.chargify.com"}`,
		`{"apiKey":"key","siteUrl":"https://evil.example.com"}`,
	} {
		_, err := chargifyExecute(executor, "chargify.list_customers", map[string]any{}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
