package finance

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const bigCommerceTestCredentials = `{"apiKey":"secret","storeHash":"abc123"}`

func TestBigCommerceExecutorActions(t *testing.T) {
	t.Parallel()

	var lastRequest *http.Request
	var lastBody []byte
	status := http.StatusOK
	body := "{}"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastRequest = r
		lastBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewBigCommerceExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	execute := func(action string, input map[string]any) map[string]any {
		t.Helper()
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: bigCommerceTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		result, ok := out.(map[string]any)
		if !ok {
			t.Fatalf("%s output = %#v", action, out)
		}
		if got := lastRequest.Header.Get("x-auth-token"); got != "secret" {
			t.Fatalf("%s x-auth-token = %q", action, got)
		}

		return result
	}
	requestBody := func() map[string]any {
		t.Helper()
		var payload map[string]any
		if err := json.Unmarshal(lastBody, &payload); err != nil {
			t.Fatalf("request body = %q: %v", lastBody, err)
		}

		return payload
	}

	status, body = http.StatusOK, `{
		"data": [
			{"id": 1, "name": "Widget", "type": "physical", "sku": "W1", "price": "9.99", "inventory_level": 5, "is_visible": true, "custom_url": {"url": "/widget"}},
			{"id": 2, "name": "Thing"}
		],
		"meta": {"pagination": {"total": 2, "count": 2, "per_page": 10, "current_page": 1, "total_pages": 1}}
	}`
	result := execute("big_commerce.list_products", map[string]any{
		"page":          1,
		"limit":         10,
		"keyword":       "widget",
		"isVisible":     true,
		"include":       []any{"variants", "images"},
		"includeFields": []any{"name"},
		"sort":          "name",
		"direction":     "asc",
	})
	if lastRequest.Method != http.MethodGet || lastRequest.URL.Path != "/catalog/products" {
		t.Fatalf("list_products request = %s %s", lastRequest.Method, lastRequest.URL.Path)
	}
	query := lastRequest.URL.Query()
	for name, want := range map[string]string{
		"page": "1", "limit": "10", "keyword": "widget", "is_visible": "true",
		"include": "variants,images", "include_fields": "name", "sort": "name", "direction": "asc",
	} {
		if got := query.Get(name); got != want {
			t.Fatalf("list_products %s = %q, want %q", name, got, want)
		}
	}
	products, _ := result["products"].([]any)
	if len(products) != 2 {
		t.Fatalf("products = %#v", result["products"])
	}
	first, _ := products[0].(map[string]any)
	if first["id"] != 1 || first["name"] != "Widget" || first["type"] != "physical" || first["sku"] != "W1" ||
		first["price"] != 9.99 || first["inventoryLevel"] != 5 || first["isVisible"] != true || first["customUrl"] != "/widget" {
		t.Fatalf("product = %#v", first)
	}
	second, _ := products[1].(map[string]any)
	if second["type"] != nil || second["sku"] != nil || second["price"] != nil || second["inventoryLevel"] != nil ||
		second["isVisible"] != nil || second["customUrl"] != nil {
		t.Fatalf("second product = %#v", second)
	}
	pagination, _ := result["pagination"].(map[string]any)
	if pagination["total"] != 2 || pagination["perPage"] != 10 || pagination["currentPage"] != 1 || pagination["totalPages"] != 1 {
		t.Fatalf("pagination = %#v", pagination)
	}

	status, body = http.StatusOK, `{"data":{"id":7,"name":"Seven"}}`
	result = execute("big_commerce.get_product", map[string]any{"productId": 7, "includeFields": []any{"name"}})
	if lastRequest.Method != http.MethodGet || lastRequest.URL.Path != "/catalog/products/7" {
		t.Fatalf("get_product request = %s %s", lastRequest.Method, lastRequest.URL.Path)
	}
	if lastRequest.URL.Query().Get("include_fields") != "name" {
		t.Fatalf("get_product query = %s", lastRequest.URL.Query().Encode())
	}
	if product, _ := result["product"].(map[string]any); product["id"] != 7 || product["name"] != "Seven" {
		t.Fatalf("get_product = %#v", result["product"])
	}

	status, body = http.StatusOK, `{"data":{"id":8,"name":"Eight"}}`
	execute("big_commerce.create_product", map[string]any{
		"name":        "Eight",
		"price":       12.5,
		"isVisible":   true,
		"categories":  []any{1, 2},
		"customUrl":   "eight",
		"description": "desc",
	})
	if lastRequest.Method != http.MethodPost || lastRequest.URL.Path != "/catalog/products" {
		t.Fatalf("create_product request = %s %s", lastRequest.Method, lastRequest.URL.Path)
	}
	payload := requestBody()
	if payload["name"] != "Eight" || payload["price"] != 12.5 || payload["is_visible"] != true ||
		payload["description"] != "desc" {
		t.Fatalf("create_product body = %#v", payload)
	}
	if categories, _ := payload["categories"].([]any); len(categories) != 2 || categories[0] != float64(1) {
		t.Fatalf("create_product categories = %#v", payload["categories"])
	}
	if custom, _ := payload["custom_url"].(map[string]any); custom["url"] != "eight" || custom["is_customized"] != true {
		t.Fatalf("create_product custom_url = %#v", payload["custom_url"])
	}

	status, body = http.StatusOK, `{"data":{"id":7,"name":"Seven","sku":"X"}}`
	execute("big_commerce.update_product", map[string]any{"productId": 7, "sku": "X"})
	if lastRequest.Method != http.MethodPut || lastRequest.URL.Path != "/catalog/products/7" {
		t.Fatalf("update_product request = %s %s", lastRequest.Method, lastRequest.URL.Path)
	}
	if payload := requestBody(); len(payload) != 1 || payload["sku"] != "X" {
		t.Fatalf("update_product body = %#v", payload)
	}

	status, body = http.StatusNoContent, ""
	result = execute("big_commerce.delete_product", map[string]any{"productId": 7})
	if lastRequest.Method != http.MethodDelete || lastRequest.URL.Path != "/catalog/products/7" {
		t.Fatalf("delete_product request = %s %s", lastRequest.Method, lastRequest.URL.Path)
	}
	if result["success"] != true || result["productId"] != 7 {
		t.Fatalf("delete_product = %#v", result)
	}
}

func TestBigCommerceExecutorInvalidInput(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"data":{"id":1,"name":"n"}}`)
	})
	executor := NewBigCommerceExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing product id", "big_commerce.get_product", map[string]any{}},
		{"no update fields", "big_commerce.update_product", map[string]any{"productId": 1}},
		{"bad limit", "big_commerce.list_products", map[string]any{"limit": "ten"}},
		{"bad category", "big_commerce.create_product", map[string]any{"categories": []any{"x"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Input:       test.input,
				Credentials: bigCommerceTestCredentials,
			})
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		})
	}
}

func TestBigCommerceExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()

	status := http.StatusOK
	body := "{}"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})
	executor := NewBigCommerceExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	for _, test := range []struct {
		name       string
		action     string
		status     int
		body       string
		code       string
		statusCode int
	}{
		{"server error", "big_commerce.list_products", http.StatusInternalServerError, `{"title":"boom"}`, "provider_error", http.StatusBadGateway},
		{"rate limit", "big_commerce.list_products", http.StatusTooManyRequests, `{"title":"slow"}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", "big_commerce.list_products", http.StatusUnauthorized, `{"title":"bad key"}`, "provider_error", http.StatusBadGateway},
		{"not found product", "big_commerce.get_product", http.StatusNotFound, `{"title":"missing"}`, "invalid_input", http.StatusUnprocessableEntity},
	} {
		t.Run(test.name, func(t *testing.T) {
			status, body = test.status, test.body
			input := map[string]any{}
			if test.action == "big_commerce.get_product" {
				input["productId"] = 1
			}
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Input:       input,
				Credentials: bigCommerceTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.statusCode)
		})
	}
}

func TestBigCommerceExecutorCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := NewBigCommerceExecutor()
	for _, credentials := range []string{
		"",
		"not-json",
		`{"apiKey":"  "}`,
		`{"apiKey":"secret"}`,
		`{"apiKey":"secret","storeHash":"bad hash"}`,
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "big_commerce.list_products",
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
