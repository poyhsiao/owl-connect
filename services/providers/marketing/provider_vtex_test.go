package marketing

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newVtexTestExecutor(t *testing.T, handler http.HandlerFunc) *vtexExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewVtexExecutor()
	executor.client, executor.baseURL, executor.override = server.Client(), server.URL, true
	return executor
}

func vtexExecute(executor *vtexExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: action, Input: input, Credentials: credentials,
	})
}

func TestVtexActions(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var gotPath, gotQuery, gotAppKey, gotAppToken string
	executor := newVtexTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotPath, gotQuery = r.URL.Path, r.URL.RawQuery
		gotAppKey, gotAppToken = r.Header.Get("x-vtex-api-appkey"), r.Header.Get("x-vtex-api-apptoken")
		mu.Unlock()
		switch r.URL.Path {
		case "/api/catalog/pvt/product/42":
			_, _ = w.Write([]byte(`{"Id":42,"Name":"Shirt"}`))
		case "/api/catalog_system/pvt/brand/list":
			_, _ = w.Write([]byte(`[{"id":1}]`))
		case "/api/catalog_system/pub/category/tree/2":
			_, _ = w.Write([]byte(`[{"id":1}]`))
		case "/api/catalog_system/pub/products/search":
			_, _ = w.Write([]byte(`[{"productId":"p1"}]`))
		default:
			_, _ = w.Write([]byte(`{"data":{"42":{"1":1}},"range":{"from":0,"to":10}}`))
		}
	})
	const creds = `{"apiKey":"appkey","appToken":"appsecret","accountName":"acme"}`

	out, err := vtexExecute(executor, "vtex.get_product", map[string]any{"productId": float64(42)}, creds)
	if err != nil {
		t.Fatalf("get_product: %v", err)
	}
	mu.Lock()
	path, appKey, appToken := gotPath, gotAppKey, gotAppToken
	mu.Unlock()
	if path != "/api/catalog/pvt/product/42" || appKey != "appkey" || appToken != "appsecret" {
		t.Fatalf("request = %s %s %s", path, appKey, appToken)
	}
	if out.(map[string]any)["product"].(map[string]any)["Name"] != "Shirt" {
		t.Fatalf("out = %#v", out)
	}

	out, err = vtexExecute(executor, "vtex.search_products", map[string]any{
		"fullText": "shirt", "filterQueries": []any{"price<50"}, "from": float64(0), "to": float64(2),
	}, creds)
	if err != nil {
		t.Fatalf("search_products: %v", err)
	}
	mu.Lock()
	query := gotQuery
	mu.Unlock()
	if !strings.Contains(query, "ft=shirt") || !strings.Contains(query, "fq=price%3C50") || !strings.Contains(query, "_to=2") {
		t.Fatalf("query = %s", query)
	}
	if _, ok := out.(map[string]any)["products"].([]any); !ok {
		t.Fatalf("out = %#v", out)
	}

	for _, tc := range []struct {
		action   string
		input    map[string]any
		wantPath string
	}{
		{"vtex.list_brands", nil, "/api/catalog_system/pvt/brand/list"},
		{"vtex.list_category_tree", map[string]any{"categoryLevels": float64(2)}, "/api/catalog_system/pub/category/tree/2"},
		{"vtex.list_product_and_sku_ids", map[string]any{"categoryId": float64(3)}, "/api/catalog_system/pvt/products/GetProductAndSkuIds"},
	} {
		if _, err := vtexExecute(executor, tc.action, tc.input, creds); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		mu.Lock()
		path = gotPath
		mu.Unlock()
		if path != tc.wantPath {
			t.Fatalf("%s path = %s, want %s", tc.action, path, tc.wantPath)
		}
	}
}

func TestVtexValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newVtexTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"bad appsecret"}}`))
	})
	const creds = `{"apiKey":"appkey","appToken":"appsecret","accountName":"acme"}`
	_, err := vtexExecute(executor, "vtex.list_category_tree", nil, creds)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = vtexExecute(executor, "vtex.search_products", map[string]any{"from": float64(0), "to": float64(100)}, creds)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = vtexExecute(executor, "vtex.list_brands", nil, `{"apiKey":"appkey"}`)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = vtexExecute(executor, "vtex.list_brands", nil, creds)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "appsecret") || strings.Contains(err.Error(), "appkey") {
		t.Fatalf("credential leaked in %v", err)
	}
}
