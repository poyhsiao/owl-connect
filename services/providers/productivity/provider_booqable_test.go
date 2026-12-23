package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const booqableTestCredentials = `{"apiKey":"booq-key","companySlug":"acme"}`

func booqableTestExecutor(server *httptest.Server) *booqableExecutor {
	return &booqableExecutor{client: server.Client(), baseURL: server.URL}
}

func booqableExecute(executor *booqableExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestBooqableActions(t *testing.T) {
	t.Parallel()
	var method, path, authorization string
	var query url.Values
	var body map[string]any
	response := `{}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, authorization, query = r.Method, r.URL.Path, r.Header.Get("Authorization"), r.URL.Query()
		body = nil
		if raw, err := io.ReadAll(r.Body); err == nil && len(raw) > 0 {
			_ = json.Unmarshal(raw, &body)
		}
		_, _ = io.WriteString(w, response)
	})
	executor := booqableTestExecutor(server)

	response = `{"data":[{"id":"1","type":"customers","attributes":{"name":"Bob"}}],"included":[{"id":"o1","type":"orders"}],"links":{"self":"x"},"meta":{"total":1}}`
	out, err := booqableExecute(executor, "booqable.list_customers", map[string]any{
		"fields":     map[string]any{"customers": "id,name"},
		"filter":     map[string]any{"name": map[string]any{"eq": "Bob"}},
		"include":    "orders",
		"pageNumber": float64(2),
		"pageSize":   float64(5),
		"sort":       "-created_at",
	}, booqableTestCredentials)
	if err != nil {
		t.Fatalf("list customers: %v", err)
	}
	if method != http.MethodGet || path != "/customers" || authorization != "Bearer booq-key" {
		t.Fatalf("request = %s %s auth=%s", method, path, authorization)
	}
	for key, want := range map[string]string{
		"fields[customers]": "id,name",
		"filter[name][eq]":  "Bob",
		"include":           "orders",
		"page[number]":      "2",
		"page[size]":        "5",
		"sort":              "-created_at",
	} {
		if got := query.Get(key); got != want {
			t.Fatalf("query[%s] = %q, want %q (%v)", key, got, want, query)
		}
	}
	list := out.(map[string]any)
	if len(list["customers"].([]any)) != 1 || len(list["included"].([]any)) != 1 {
		t.Fatalf("out = %#v", list)
	}
	if list["meta"].(map[string]any)["total"] != float64(1) {
		t.Fatalf("meta = %#v", list["meta"])
	}

	response = `{"data":{"id":"42","type":"orders"}}`
	out, err = booqableExecute(executor, "booqable.get_order", map[string]any{
		"orderId": "42", "include": "customer",
	}, booqableTestCredentials)
	if err != nil {
		t.Fatalf("get order: %v", err)
	}
	if path != "/orders/42" || query.Get("include") != "customer" {
		t.Fatalf("request = %s query=%v", path, query)
	}
	if out.(map[string]any)["order"].(map[string]any)["id"] != "42" {
		t.Fatalf("out = %#v", out)
	}

	response = `{"data":[]}`
	if _, err := booqableExecute(executor, "booqable.search_orders", map[string]any{
		"search": map[string]any{"filter": map[string]any{"status": "active"}},
	}, booqableTestCredentials); err != nil {
		t.Fatalf("search orders: %v", err)
	}
	if method != http.MethodPost || path != "/orders/search" {
		t.Fatalf("request = %s %s", method, path)
	}
	if body["filter"].(map[string]any)["status"] != "active" {
		t.Fatalf("body = %#v", body)
	}

	response = `{"data":{"id":"9","type":"companies","attributes":{"name":"Acme"}}}`
	if _, err := booqableExecute(executor, "booqable.get_current_company", map[string]any{
		"extraFields": map[string]any{"companies": "subscription"},
	}, booqableTestCredentials); err != nil {
		t.Fatalf("get current company: %v", err)
	}
	if path != "/companies/current" || query.Get("extra_fields[companies]") != "subscription" {
		t.Fatalf("request = %s query=%v", path, query)
	}
}

func TestBooqableInvalidInput(t *testing.T) {
	t.Parallel()
	executor := booqableTestExecutor(providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}))
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"booqable.get_customer", map[string]any{}},
		{"booqable.get_product_group", map[string]any{}},
		{"booqable.search_customers", map[string]any{}},
	} {
		_, err := booqableExecute(executor, test.action, test.input, booqableTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := booqableExecute(executor, "booqable.unknown", map[string]any{}, booqableTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestBooqableUpstreamErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	response := `{"message":"nope"}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	})
	executor := booqableTestExecutor(server)
	for _, test := range []struct {
		status int
		code   string
	}{
		{http.StatusUnprocessableEntity, "invalid_input"},
		{http.StatusUnauthorized, "provider_error"},
		{http.StatusTooManyRequests, "rate_limited"},
		{http.StatusInternalServerError, "provider_error"},
	} {
		status = test.status
		_, err := booqableExecute(executor, "booqable.list_orders", map[string]any{}, booqableTestCredentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	status = http.StatusNotFound
	_, err := booqableExecute(executor, "booqable.get_order", map[string]any{"orderId": "42"}, booqableTestCredentials)
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	status = http.StatusOK
	response = `{"data":"bad"}`
	_, err = booqableExecute(executor, "booqable.list_orders", map[string]any{}, booqableTestCredentials)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	response = `not json`
	_, err = booqableExecute(executor, "booqable.list_orders", map[string]any{}, booqableTestCredentials)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestBooqableCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := booqableTestExecutor(providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}))
	for _, credentials := range []string{
		"", "not-json", `{}`, `{"apiKey":" "}`,
		`{"apiKey":"key"}`, `{"apiKey":"key","companySlug":"https://acme.booqable.com"}`,
		`{"apiKey":"key","companySlug":"bad slug"}`,
	} {
		_, err := booqableExecute(executor, "booqable.list_orders", map[string]any{}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestBooqableProxyAuthorizesBearer(t *testing.T) {
	t.Parallel()

	name, value := NewBooqableProxy().forward.Authorize("secret")
	if name != "Authorization" || value != "Bearer secret" {
		t.Fatalf("authorize = %s %q", name, value)
	}
}

func TestBooqableIdentity(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"data":{"id":"9","type":"companies","attributes":{"name":"Acme"}}}`)
	})
	identity, err := booqableTestExecutor(server).QueryIdentity(context.Background(), booqableTestCredentials)
	if err != nil || identity != "booqable:9" {
		t.Fatalf("identity = %q err = %v", identity, err)
	}

	server = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":"bad token"}`)
	})
	_, err = booqableTestExecutor(server).QueryIdentity(context.Background(), booqableTestCredentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}
