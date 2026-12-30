package finance

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
)

func TestAltovizExecutorActions(t *testing.T) {
	t.Parallel()

	type recordedRequest struct {
		method string
		path   string
		query  url.Values
		key    string
		body   map[string]any
	}
	var requests []recordedRequest
	status := http.StatusOK
	body := `[]`
	headers := map[string]string{}
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		request := recordedRequest{method: r.Method, path: r.URL.Path, query: r.URL.Query(), key: r.Header.Get("x-api-key")}
		if raw, _ := io.ReadAll(r.Body); len(raw) > 0 {
			_ = json.Unmarshal(raw, &request.body)
		}
		requests = append(requests, request)
		for name, value := range headers {
			w.Header().Set(name, value)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewAltovizExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()
	credentials := `{"apiKey":"secret"}`

	run := func(action string, input map[string]any) (any, error) {
		return executor.Execute(ctx, contract.ExecuteRequest{ActionID: action, Input: input, Credentials: credentials})
	}

	// Successful list keeps the header pagination.
	body = `[{"id":1,"name":"Acme"}]`
	headers = map[string]string{
		"x-page-index":   "2",
		"x-page-size":    "5",
		"x-page-count":   "3",
		"x-record-count": "12",
		"x-page-next":    "/next",
		"x-page-prev":    "/prev",
	}
	out, err := run("altoviz.list_customers", map[string]any{"pageIndex": 2, "pageSize": 5, "orderBy": "name", "query": "acme"})
	if err != nil {
		t.Fatalf("list_customers: %v", err)
	}
	list := out.(map[string]any)
	pagination := list["pagination"].(map[string]any)
	if pagination["pageIndex"] != 2 || pagination["pageSize"] != 5 || pagination["pageCount"] != 3 ||
		pagination["recordCount"] != 12 || pagination["next"] != "/next" || pagination["previous"] != "/prev" {
		t.Fatalf("pagination = %#v", pagination)
	}
	if customers := list["customers"].([]any); len(customers) != 1 {
		t.Fatalf("customers = %#v", customers)
	}
	if got := requests[0]; got.path != "/v1/Customers" || got.query.Get("PageIndex") != "2" ||
		got.query.Get("PageSize") != "5" || got.query.Get("OrderBy") != "name" || got.query.Get("query") != "acme" ||
		got.key != "secret" {
		t.Fatalf("list request = %#v", got)
	}

	// Defaults are page 1 of 10.
	if _, err := run("altoviz.list_customers", nil); err != nil {
		t.Fatalf("list_customers defaults: %v", err)
	}
	if got := requests[1].query; got.Get("PageIndex") != "1" || got.Get("PageSize") != "10" {
		t.Fatalf("default query = %v", got)
	}

	// get_customer addresses one customer by its numeric id.
	body = `{"id":42,"email":"a@example.com"}`
	out, err = run("altoviz.get_customer", map[string]any{"customerId": 42})
	if err != nil {
		t.Fatalf("get_customer: %v", err)
	}
	if customer := out.(map[string]any)["customer"].(map[string]any); customer["id"] != float64(42) {
		t.Fatalf("customer = %#v", customer)
	}
	if requests[2].path != "/v1/Customers/42" {
		t.Fatalf("get path = %s", requests[2].path)
	}

	// find_customers forwards every supplied criterion.
	body = `[{"id":7}]`
	if _, err := run("altoviz.find_customers", map[string]any{"email": "a@example.com", "number": "N-1"}); err != nil {
		t.Fatalf("find_customers: %v", err)
	}
	if got := requests[3].query; got.Get("email") != "a@example.com" || got.Get("number") != "N-1" || got.Has("internalId") {
		t.Fatalf("find query = %v", got)
	}

	// create_customer posts the input verbatim.
	body = `{"id":7}`
	if _, err := run("altoviz.create_customer", map[string]any{"companyName": "Acme", "active": true}); err != nil {
		t.Fatalf("create_customer: %v", err)
	}
	if got := requests[4]; got.method != http.MethodPost || got.path != "/v1/Customers" ||
		got.body["companyName"] != "Acme" || got.body["active"] != true {
		t.Fatalf("create request = %#v", got)
	}

	// Invalid input never reaches the upstream.
	before := len(requests)
	for _, testCase := range []struct {
		action string
		input  map[string]any
	}{
		{"altoviz.list_customers", map[string]any{"pageSize": 101}},
		{"altoviz.list_customers", map[string]any{"pageIndex": 0}},
		{"altoviz.get_customer", map[string]any{"customerId": 0}},
		{"altoviz.find_customers", map[string]any{}},
	} {
		_, err := run(testCase.action, testCase.input)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	if len(requests) != before {
		t.Fatalf("invalid input reached upstream: %d requests", len(requests)-before)
	}

	// Upstream failures map onto the runtime conventions.
	status, body = http.StatusInternalServerError, `{"message":"boom"}`
	_, err = run("altoviz.list_customers", nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	status, body = http.StatusNotFound, `{"message":"missing"}`
	_, err = run("altoviz.get_customer", map[string]any{"customerId": 1})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	status, body = http.StatusTooManyRequests, `{"message":"slow down"}`
	_, err = run("altoviz.list_customers", nil)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	status, body = http.StatusUnauthorized, `{"message":"bad key"}`
	_, err = run("altoviz.list_customers", nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	// A malformed success payload is a provider error.
	status, body = http.StatusOK, `not json`
	_, err = run("altoviz.list_customers", nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	// Missing or malformed credentials are credential errors.
	for _, credential := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "altoviz.list_customers", Credentials: credential})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	// Unknown actions are indistinguishable from nonexistent ones.
	_, err = run("altoviz.nope", nil)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAltovizProxyInjectsAPIKey(t *testing.T) {
	t.Parallel()

	var path string
	var key string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		path, key = r.URL.Path, r.Header.Get("x-api-key")
		_, _ = io.WriteString(w, `{"ok":true}`)
	})

	cfg := config.FromEnv(config.NewEnv(map[string]string{"APP_KEY": "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="}))
	ctx := laraveltest.New(t, laravel.Options{Config: cfg}).Context()
	proxy := NewAltovizProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = func(string) ([]net.IP, error) { return []net.IP{net.ParseIP("93.184.216.34")}, nil }

	response, err := proxy.Proxy(ctx, contract.ProxyRequest{Path: "/v1/Customers", Credentials: `{"apiKey":"secret"}`})
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if response.Status != http.StatusOK || path != "/v1/Customers" || key != "secret" {
		t.Fatalf("proxy response = %#v, path = %s, key = %s", response, path, key)
	}

	_, err = proxy.Proxy(ctx, contract.ProxyRequest{Path: "/v1/Customers", Credentials: ""})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
}
