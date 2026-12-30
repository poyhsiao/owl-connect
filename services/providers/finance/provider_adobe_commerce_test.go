package finance

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func adobeCommerceTestExecutor(t *testing.T, handler http.HandlerFunc) (*adobeCommerceExecutor, string) {
	t.Helper()

	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	executor := NewAdobeCommerceExecutor()
	executor.client = server.Client()

	return executor, fmt.Sprintf(`{"apiKey":"token","baseUrl":%q,"storeCode":"default"}`, server.URL)
}

func adobeCommerceExecute(executor *adobeCommerceExecutor, action string, input map[string]any, credentials string) (any, error) {
	ctx := contract.WithNetworkPolicy(context.Background(), contract.NetworkPolicy{AllowPrivateNetwork: true})
	return executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestAdobeCommerceActions(t *testing.T) {
	t.Parallel()
	var lastPath, lastAuth string
	var lastQuery url.Values
	executor, credentials := adobeCommerceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastQuery, lastAuth = r.URL.Path, r.URL.Query(), r.Header.Get("authorization")
		switch r.URL.Path {
		case "/rest/default/V1/products":
			_, _ = io.WriteString(w, `{"items":[{"id":1,"sku":"sku-1","name":"Shirt","price":19.99,"type_id":"simple","custom_attributes":[{"attribute_code":"color","value":"red"}],"extension_attributes":{"x":1}}],"search_criteria":{"filter_groups":[]},"total_count":1}`)
		case "/rest/default/V1/products/sku-1":
			_, _ = io.WriteString(w, `{"id":1,"sku":"sku-1","name":"Shirt"}`)
		case "/rest/default/V1/categories":
			_, _ = io.WriteString(w, `{"id":2,"name":"Root","children_data":[{"id":3,"name":"Child"}]}`)
		case "/rest/default/V1/categories/5":
			_, _ = io.WriteString(w, `{"id":5,"parent_id":2,"name":"Shoes","is_active":true}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := adobeCommerceExecute(executor, "adobe_commerce.list_products", map[string]any{
		"filterGroups": []any{map[string]any{"filters": []any{
			map[string]any{"field": "sku", "value": "sku-1", "conditionType": "eq"},
		}}},
		"sortOrders":  []any{map[string]any{"field": "name", "direction": "ASC"}},
		"pageSize":    float64(10),
		"currentPage": float64(2),
		"fields":      "items[sku,name]",
	}, credentials)
	if err != nil {
		t.Fatalf("list_products: %v", err)
	}
	if lastPath != "/rest/default/V1/products" || lastAuth != "Bearer token" {
		t.Fatalf("request = %s authorization=%q", lastPath, lastAuth)
	}
	if lastQuery.Get("searchCriteria[filter_groups][0][filters][0][field]") != "sku" ||
		lastQuery.Get("searchCriteria[filter_groups][0][filters][0][value]") != "sku-1" ||
		lastQuery.Get("searchCriteria[filter_groups][0][filters][0][condition_type]") != "eq" {
		t.Fatalf("query = %v", lastQuery)
	}
	if lastQuery.Get("searchCriteria[sortOrders][0][field]") != "name" ||
		lastQuery.Get("searchCriteria[sortOrders][0][direction]") != "ASC" ||
		lastQuery.Get("searchCriteria[pageSize]") != "10" ||
		lastQuery.Get("searchCriteria[currentPage]") != "2" ||
		lastQuery.Get("fields") != "items[sku,name]" {
		t.Fatalf("query = %v", lastQuery)
	}
	result := out.(map[string]any)
	if result["totalCount"] != 1 {
		t.Fatalf("result = %#v", result)
	}
	product := result["products"].([]any)[0].(map[string]any)
	if product["sku"] != "sku-1" || product["price"] != 19.99 || product["customAttributes"].([]any)[0].(map[string]any)["attribute_code"] != "color" {
		t.Fatalf("product = %#v", product)
	}

	out, err = adobeCommerceExecute(executor, "adobe_commerce.get_product", map[string]any{
		"sku":         "sku-1",
		"editMode":    true,
		"storeId":     float64(2),
		"forceReload": true,
	}, credentials)
	if err != nil {
		t.Fatalf("get_product: %v", err)
	}
	if lastPath != "/rest/default/V1/products/sku-1" || lastQuery.Get("editMode") != "true" ||
		lastQuery.Get("storeId") != "2" || lastQuery.Get("forceReload") != "true" {
		t.Fatalf("request = %s?%v", lastPath, lastQuery)
	}
	if out.(map[string]any)["product"].(map[string]any)["sku"] != "sku-1" {
		t.Fatalf("out = %#v", out)
	}

	out, err = adobeCommerceExecute(executor, "adobe_commerce.list_categories", map[string]any{
		"rootCategoryId": float64(2),
		"depth":          float64(3),
	}, credentials)
	if err != nil {
		t.Fatalf("list_categories: %v", err)
	}
	category := out.(map[string]any)["category"].(map[string]any)
	if category["name"] != "Root" || len(category["children"].([]any)) != 1 {
		t.Fatalf("category = %#v", category)
	}

	out, err = adobeCommerceExecute(executor, "adobe_commerce.get_category", map[string]any{
		"categoryId": float64(5),
		"storeId":    float64(1),
	}, credentials)
	if err != nil {
		t.Fatalf("get_category: %v", err)
	}
	if lastPath != "/rest/default/V1/categories/5" || lastQuery.Get("storeId") != "1" {
		t.Fatalf("request = %s?%v", lastPath, lastQuery)
	}
	category = out.(map[string]any)["category"].(map[string]any)
	if category["isActive"] != true || category["parentId"] != 2 {
		t.Fatalf("category = %#v", category)
	}
}

func TestAdobeCommerceInputErrors(t *testing.T) {
	t.Parallel()
	executor, credentials := adobeCommerceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"adobe_commerce.get_product", map[string]any{}},
		{"adobe_commerce.get_category", map[string]any{}},
		{"adobe_commerce.get_category", map[string]any{"categoryId": "5"}},
		{"adobe_commerce.list_products", map[string]any{"pageSize": "ten"}},
		{"adobe_commerce.list_products", map[string]any{"filterGroups": []any{map[string]any{"filters": []any{map[string]any{"field": "sku"}}}}}},
	} {
		_, err := adobeCommerceExecute(executor, test.action, test.input, credentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := adobeCommerceExecute(executor, "adobe_commerce.unknown", map[string]any{}, credentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAdobeCommerceUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"message":"denied"}`, "provider_error"},
		{http.StatusNotFound, `{"message":"missing"}`, "provider_error"},
		{http.StatusInternalServerError, `{"message":"boom"}`, "provider_error"},
		{http.StatusOK, `[]`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
	}
	for _, test := range tests {
		executor, credentials := adobeCommerceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})

		_, err := adobeCommerceExecute(executor, "adobe_commerce.list_products", map[string]any{}, credentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestAdobeCommerceCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := NewAdobeCommerceExecutor()
	executor.client = http.DefaultClient

	for _, credentials := range []string{
		"",
		"not-json",
		`{}`,
		`{"apiKey":"token"}`,
		`{"apiKey":"token","baseUrl":"ftp://shop.example.com"}`,
		`{"apiKey":"token","baseUrl":"https://user:pass@shop.example.com"}`,
		`{"apiKey":"token","baseUrl":"https://127.0.0.1"}`,
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "adobe_commerce.list_products", Input: map[string]any{}, Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
