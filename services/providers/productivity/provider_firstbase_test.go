package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func firstbaseTestExecutor(t *testing.T, handler http.HandlerFunc) *firstbaseExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &firstbaseExecutor{client: server.Client(), baseURL: server.URL}
}

func firstbaseExecute(e *firstbaseExecutor, action string, input map[string]any) (any, error) {
	return e.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: `{"apiKey":"fb-secret"}`,
	})
}

func TestFirstbaseExecutorActions(t *testing.T) {
	t.Parallel()
	var method, path, query, auth string
	e := firstbaseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, query, auth = r.Method, r.URL.EscapedPath(), r.URL.RawQuery, r.Header.Get("Authorization")
		switch {
		case path == "/api/v1/brands" || path == "/api/v1/categories":
			_, _ = w.Write([]byte(`{"data":[{"id":1}],"pageNumber":1,"size":10,"totalElements":1,"totalPages":1}`))
		case strings.HasPrefix(path, "/api/v1/inventory/"):
			_, _ = w.Write([]byte(`{"id":"inv-1"}`))
		case strings.HasPrefix(path, "/api/v1/catalog/skus/"):
			_, _ = w.Write([]byte(`{"sku":"sku-1"}`))
		case path == "/api/v1/inventory" || path == "/api/v1/catalog/skus":
			_, _ = w.Write([]byte(`[{"id":1}]`))
		}
	})

	out, err := firstbaseExecute(e, "firstbase.list_inventory", map[string]any{"page": 1, "size": 10, "categories": []any{"laptop", "phone"}})
	if err != nil || method != http.MethodGet || auth != "ApiKey fb-secret" || query != "categories=laptop&categories=phone&page=1&size=10" {
		t.Fatalf("list_inventory: %v %s %s %s", err, method, auth, query)
	}
	if len(out.(map[string]any)["inventory"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}

	out, err = firstbaseExecute(e, "firstbase.get_inventory", map[string]any{"inventoryId": "inv/1"})
	if err != nil || path != "/api/v1/inventory/inv%2F1" || out.(map[string]any)["inventory"] == nil {
		t.Fatalf("get_inventory: %v %s %#v", err, path, out)
	}

	_, err = firstbaseExecute(e, "firstbase.list_catalog_skus", map[string]any{"page": 1})
	if err != nil || path != "/api/v1/catalog/skus" {
		t.Fatalf("list_catalog_skus: %v %s", err, path)
	}

	out, err = firstbaseExecute(e, "firstbase.get_catalog_sku", map[string]any{"skuId": "sku-1"})
	if err != nil || path != "/api/v1/catalog/skus/sku-1" || out.(map[string]any)["sku"] == nil {
		t.Fatalf("get_catalog_sku: %v %s %#v", err, path, out)
	}

	out, err = firstbaseExecute(e, "firstbase.list_brands", map[string]any{"active": true, "size": 10})
	if err != nil || path != "/api/v1/brands" || query != "active=true&size=10" || out.(map[string]any)["totalElements"] != float64(1) {
		t.Fatalf("list_brands: %v %s %s %#v", err, path, query, out)
	}

	_, err = firstbaseExecute(e, "firstbase.list_categories", nil)
	if err != nil || path != "/api/v1/categories" {
		t.Fatalf("list_categories: %v %s", err, path)
	}
}

func TestFirstbaseExecutorValidation(t *testing.T) {
	t.Parallel()
	e := firstbaseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream request: %s", r.URL)
	})
	_, err := firstbaseExecute(e, "firstbase.unknown", nil)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"firstbase.get_inventory", map[string]any{}},
		{"firstbase.get_catalog_sku", map[string]any{"skuId": ""}},
		{"firstbase.list_inventory", map[string]any{"personId": "p", "assignedEmail": "a@example.com"}},
		{"firstbase.list_inventory", map[string]any{"sortDirection": "SIDEWAYS"}},
		{"firstbase.list_inventory", map[string]any{"sortBy": "unknown"}},
		{"firstbase.list_brands", map[string]any{"size": 101}},
	} {
		_, err = firstbaseExecute(e, tc.action, tc.input)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
}

func TestFirstbaseExecutorErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	e := firstbaseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad fb-secret"}`))
	})
	_, err := firstbaseExecute(e, "firstbase.list_brands", nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "fb-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	e429 := firstbaseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = firstbaseExecute(e429, "firstbase.list_brands", nil)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", 429)

	bad := firstbaseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"pageNumber":"bad"}`))
	})
	_, err = firstbaseExecute(bad, "firstbase.list_brands", nil)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestFirstbaseExecutorCredentialErrors(t *testing.T) {
	t.Parallel()
	e := firstbaseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})
	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := e.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "firstbase.list_brands", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
