package finance

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
)

func TestAnrokExecutorActions(t *testing.T) {
	t.Parallel()

	type recordedRequest struct {
		method        string
		path          string
		authorization string
		body          map[string]any
	}
	var requests []recordedRequest
	status := http.StatusOK
	body := `{"customers":[],"hasMore":false,"nextCursor":null}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		request := recordedRequest{method: r.Method, path: r.URL.Path, authorization: r.Header.Get("Authorization")}
		if raw, _ := io.ReadAll(r.Body); len(raw) > 0 {
			_ = json.Unmarshal(raw, &request.body)
		}
		requests = append(requests, request)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewAnrokExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()
	credentials := `{"apiKey":"secret"}`

	run := func(action string, input map[string]any) (any, error) {
		return executor.Execute(ctx, contract.ExecuteRequest{ActionID: action, Input: input, Credentials: credentials})
	}

	// list_customers posts cursor and limit to the seller endpoint.
	out, err := run("anrok.list_customers", map[string]any{"cursor": "abc", "limit": 25})
	if err != nil {
		t.Fatalf("list_customers: %v", err)
	}
	if record := out.(map[string]any); record["hasMore"] != false {
		t.Fatalf("list_customers out = %#v", out)
	}
	if got := requests[0]; got.method != http.MethodPost || got.path != "/v1/seller/customers/list" ||
		got.authorization != "Bearer secret" || got.body["cursor"] != "abc" || got.body["limit"] != float64(25) {
		t.Fatalf("list request = %#v", got)
	}

	// get_customer encodes the id and returns the customer itself.
	body = `{"id":"cus_1","name":"Acme","emailAddress":null}`
	out, err = run("anrok.get_customer", map[string]any{"customerId": "cus_1"})
	if err != nil {
		t.Fatalf("get_customer: %v", err)
	}
	if record := out.(map[string]any); record["id"] != "cus_1" {
		t.Fatalf("get_customer out = %#v", out)
	}
	if requests[1].path != "/v1/seller/customers/id:cus_1/get" {
		t.Fatalf("get path = %s", requests[1].path)
	}

	// list_transactions forwards a filter and caps the limit at 20.
	body = `{"transactions":[],"hasMore":true,"nextCursor":"next"}`
	if _, err := run("anrok.list_transactions", map[string]any{
		"limit":  20,
		"filter": map[string]any{"type": "lastModifiedAfter", "value": "2026-01-01T00:00:00Z"},
	}); err != nil {
		t.Fatalf("list_transactions: %v", err)
	}
	if filter := requests[2].body["filter"].(map[string]any); filter["type"] != "lastModifiedAfter" {
		t.Fatalf("filter = %#v", filter)
	}

	// list_filings omits an absent filter rather than sending null.
	body = `{"filings":[],"hasMore":false,"nextCursor":null}`
	if _, err := run("anrok.list_filings", map[string]any{"limit": 3}); err != nil {
		t.Fatalf("list_filings: %v", err)
	}
	if _, hasFilter := requests[3].body["filter"]; hasFilter {
		t.Fatalf("filings body = %#v", requests[3].body)
	}

	// get_product returns the product object.
	body = `{"externalId":"prod_1","taxCategoryId":{"type":"standard","id":"tx_1"},"name":"Widget","description":"A widget"}`
	if _, err := run("anrok.get_product", map[string]any{"externalId": "prod_1"}); err != nil {
		t.Fatalf("get_product: %v", err)
	}
	if requests[4].path != "/v1/seller/products/externalId:prod_1/get" {
		t.Fatalf("product path = %s", requests[4].path)
	}

	// list_product_tax_categories returns the payload untouched.
	body = `{"productTaxCategories":[{"id":{"type":"standard","id":"tx_1"},"name":"Standard"}]}`
	if _, err := run("anrok.list_product_tax_categories", nil); err != nil {
		t.Fatalf("list_product_tax_categories: %v", err)
	}

	// list_product_mappings requires an array payload.
	body = `[{"billingId":"sku_1","anrokId":"prod_1"}]`
	out, err = run("anrok.list_product_mappings", map[string]any{"integrationId": "int_1"})
	if err != nil {
		t.Fatalf("list_product_mappings: %v", err)
	}
	if mappings := out.([]any); len(mappings) != 1 {
		t.Fatalf("mappings = %#v", mappings)
	}
	if requests[6].path != "/v1/seller/integrations/id:int_1/productIdMapping/list" {
		t.Fatalf("mappings path = %s", requests[6].path)
	}

	// Invalid input never reaches the upstream.
	before := len(requests)
	for _, testCase := range []struct {
		action string
		input  map[string]any
	}{
		{"anrok.list_customers", map[string]any{"limit": 101}},
		{"anrok.list_transactions", map[string]any{"limit": 21}},
		{"anrok.list_transactions", map[string]any{"cursor": "abc", "filter": map[string]any{"type": "filingInfo"}}},
		{"anrok.list_filings", map[string]any{"cursor": "abc", "filter": map[string]any{}}},
		{"anrok.get_customer", map[string]any{}},
		{"anrok.get_product", map[string]any{"externalId": ""}},
		{"anrok.list_product_mappings", map[string]any{}},
	} {
		_, err := run(testCase.action, testCase.input)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	if len(requests) != before {
		t.Fatalf("invalid input reached upstream: %d requests", len(requests)-before)
	}

	// Upstream failures map onto the runtime conventions.
	status, body = http.StatusInternalServerError, `{"message":"boom"}`
	_, err = run("anrok.list_customers", nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	status, body = http.StatusNotFound, `{"message":"missing"}`
	_, err = run("anrok.get_customer", map[string]any{"customerId": "cus_1"})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusNotFound)
	status, body = http.StatusTooManyRequests, `{"message":"slow down"}`
	_, err = run("anrok.list_customers", nil)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	status, body = http.StatusForbidden, `{"message":"bad key"}`
	_, err = run("anrok.list_customers", nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	// A non-array mappings payload is a provider error.
	status, body = http.StatusOK, `{"unexpected":true}`
	_, err = run("anrok.list_product_mappings", map[string]any{"integrationId": "int_1"})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	// Missing or malformed credentials are credential errors.
	for _, credential := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "anrok.list_customers", Credentials: credential})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	// Unknown actions are indistinguishable from nonexistent ones.
	_, err = run("anrok.nope", nil)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAnrokProxyInjectsBearerToken(t *testing.T) {
	t.Parallel()

	var authorization string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"ok":true}`)
	})

	cfg := config.FromEnv(config.NewEnv(map[string]string{"APP_KEY": "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="}))
	ctx := laraveltest.New(t, laravel.Options{Config: cfg}).Context()
	proxy := NewAnrokProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = func(string) ([]net.IP, error) { return []net.IP{net.ParseIP("93.184.216.34")}, nil }

	if _, err := proxy.Proxy(ctx, contract.ProxyRequest{Path: "/v1/seller/customers/list", Credentials: `{"apiKey":"secret"}`}); err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if authorization != "Bearer secret" {
		t.Fatalf("authorization = %q", authorization)
	}
}
