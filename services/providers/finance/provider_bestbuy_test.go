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

const bestbuyTestCredentials = `{"apiKey":"secret"}`

func TestBestbuyExecutorActions(t *testing.T) {
	t.Parallel()

	var lastRequest *http.Request
	status := http.StatusOK
	body := "{}"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastRequest = r
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewBestbuyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	execute := func(action string, input map[string]any) map[string]any {
		t.Helper()
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: bestbuyTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		result, ok := out.(map[string]any)
		if !ok {
			t.Fatalf("%s output = %#v", action, out)
		}
		if got := lastRequest.URL.Query().Get("apiKey"); got != "secret" {
			t.Fatalf("%s apiKey = %q", action, got)
		}
		if got := lastRequest.URL.Query().Get("format"); got != "json" {
			t.Fatalf("%s format = %q", action, got)
		}

		return result
	}

	status, body = http.StatusOK, `{"categories":[{"id":"cat1"}],"from":1,"to":1,"total":1,"currentPage":1,"totalPages":1}`
	result := execute("bestbuy.get_categories", map[string]any{
		"id":       "cat1|cat2",
		"name":     "TV",
		"page":     2,
		"pageSize": 5,
		"show":     "name",
		"sort":     "name.asc",
	})
	if lastRequest.URL.Path != `/v1/categories(id=cat1|id=cat2&name="TV")` {
		t.Fatalf("get_categories path = %s", lastRequest.URL.Path)
	}
	query := lastRequest.URL.Query()
	if query.Get("page") != "2" || query.Get("pageSize") != "5" || query.Get("show") != "name" || query.Get("sort") != "name.asc" {
		t.Fatalf("get_categories query = %s", query.Encode())
	}
	if categories, _ := result["categories"].([]any); len(categories) != 1 {
		t.Fatalf("categories = %#v", result["categories"])
	}

	status, body = http.StatusOK, `{"categories":[{"id":"cat1","name":"TV"}]}`
	result = execute("bestbuy.get_category_details", map[string]any{"id": "cat1", "show": "name"})
	if lastRequest.URL.Path != "/v1/categories(id=cat1)" || lastRequest.URL.Query().Get("pageSize") != "1" {
		t.Fatalf("get_category_details request = %s?%s", lastRequest.URL.Path, lastRequest.URL.Query().Encode())
	}
	if result["id"] != "cat1" || result["name"] != "TV" {
		t.Fatalf("get_category_details = %#v", result)
	}

	status, body = http.StatusOK, `{"products":[{"sku":123,"name":"Widget"}]}`
	execute("bestbuy.get_products", map[string]any{
		"sku":            123,
		"upc":            "0123",
		"name":           "Widget",
		"salePrice":      ">100",
		"categoryPathId": "cat",
	})
	for _, clause := range []string{"sku=123", `name="Widget"`, "salePrice>100", "upc=0123", "categoryPath.id=cat"} {
		if !strings.Contains(lastRequest.URL.Path, clause) {
			t.Fatalf("get_products path = %s, missing %s", lastRequest.URL.Path, clause)
		}
	}

	status, body = http.StatusOK, `{"products":[{"sku":"abc","name":"Widget"}]}`
	result = execute("bestbuy.get_product_details", map[string]any{"sku": "abc"})
	if lastRequest.URL.Path != "/v1/products(sku=abc)" {
		t.Fatalf("get_product_details path = %s", lastRequest.URL.Path)
	}
	if result["sku"] != "abc" {
		t.Fatalf("get_product_details = %#v", result)
	}

	status, body = http.StatusOK, `{"reviews":[{"id":"r1"}]}`
	execute("bestbuy.get_reviews", map[string]any{"sku": "abc", "reviewer": "Ada", "minScore": 1, "maxScore": 5})
	for _, clause := range []string{"sku=abc", `reviewer="Ada"`, "rating>=1", "rating<=5"} {
		if !strings.Contains(lastRequest.URL.Path, clause) {
			t.Fatalf("get_reviews path = %s, missing %s", lastRequest.URL.Path, clause)
		}
	}

	status, body = http.StatusOK, `{"reviews":[{"id":"r1"}]}`
	result = execute("bestbuy.get_review_details", map[string]any{"id": "r1"})
	if lastRequest.URL.Path != "/v1/reviews(id=r1)" || result["id"] != "r1" {
		t.Fatalf("get_review_details = %s %#v", lastRequest.URL.Path, result)
	}

	status, body = http.StatusOK, `{"stores":[{"storeId":7}]}`
	execute("bestbuy.get_stores", map[string]any{
		"geo":        map[string]any{"lat": 37.5, "long": -122.5, "radius": 5},
		"city":       "San Jose",
		"state":      "CA",
		"storeId":    7,
		"storeType":  "BIG_BOX",
		"postalCode": "95101",
		"services":   "Geek Squad",
	})
	for _, clause := range []string{"area(37.5,-122.5,5)", `city="San Jose"`, `region="CA"`, "storeId=7", `storeType="BIG_BOX"`, "postalCode=95101", `services="Geek Squad"`} {
		if !strings.Contains(lastRequest.URL.Path, clause) {
			t.Fatalf("get_stores path = %s, missing %s", lastRequest.URL.Path, clause)
		}
	}

	status, body = http.StatusOK, `{"stores":[{"storeId":7,"city":"San Jose"}]}`
	result = execute("bestbuy.get_store_details", map[string]any{"storeId": 7})
	if lastRequest.URL.Path != "/v1/stores(storeId=7)" || result["city"] != "San Jose" {
		t.Fatalf("get_store_details = %s %#v", lastRequest.URL.Path, result)
	}
}

func TestBestbuyExecutorInvalidInput(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"categories":[]}`)
	})
	executor := NewBestbuyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing category id", "bestbuy.get_category_details", map[string]any{}},
		{"missing sku", "bestbuy.get_product_details", map[string]any{}},
		{"missing store id", "bestbuy.get_store_details", map[string]any{}},
		{"review range", "bestbuy.get_reviews", map[string]any{"minScore": 5, "maxScore": 1}},
		{"geo latitude", "bestbuy.get_stores", map[string]any{"geo": map[string]any{"long": 1.0}}},
		{"invalid quoted text", "bestbuy.get_categories", map[string]any{"name": `"bad\q"`}},
		{"missing item", "bestbuy.get_category_details", map[string]any{"id": "cat1"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Input:       test.input,
				Credentials: bestbuyTestCredentials,
			})
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		})
	}
}

func TestBestbuyExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()

	status := http.StatusOK
	body := "{}"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})
	executor := NewBestbuyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	for _, test := range []struct {
		status     int
		body       string
		code       string
		statusCode int
	}{
		{http.StatusInternalServerError, `{"message":"boom"}`, "provider_error", http.StatusBadGateway},
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{http.StatusUnauthorized, `{"error":"bad key"}`, "provider_error", http.StatusBadGateway},
		{http.StatusBadRequest, `{"error":"bad"}`, "provider_error", http.StatusBadRequest},
	} {
		status, body = test.status, test.body
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "bestbuy.get_categories",
			Credentials: bestbuyTestCredentials,
		})
		providertest.RequireRuntimeStatus(t, err, test.code, test.statusCode)
	}
}

func TestBestbuyExecutorCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := NewBestbuyExecutor()
	for _, credentials := range []string{"", "not-json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "bestbuy.get_categories",
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
