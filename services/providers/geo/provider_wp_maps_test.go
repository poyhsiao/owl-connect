package geo

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const wpMapsTestCredentials = `{"apiKey":"wpmaps-secret","clientId":"wpmaps-client"}`

func newWpMapsTestExecutor(t *testing.T, handler http.HandlerFunc) *wpMapsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWpMapsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/v1"
	return executor
}

func TestWpMapsActions(t *testing.T) {
	t.Parallel()
	var gotMethod, gotPath, gotQuery, gotBody string
	executor := newWpMapsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotQuery = r.Method, r.URL.Path, r.URL.RawQuery
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		_, _ = w.Write([]byte(`{"header":{"status":"OK"},"data":[]}`))
	})

	checks := []struct {
		action, method, path, body string
		input                      map[string]any
	}{
		{"wp_maps.create_products", http.MethodPost, "/v1/products/save", `"data":[{"id":1}]`,
			map[string]any{"products": []any{map[string]any{"id": 1}}}},
		{"wp_maps.update_products", http.MethodPost, "/v1/products/save", `"data":[{"id":1}]`,
			map[string]any{"products": []any{map[string]any{"id": 1}}}},
		{"wp_maps.delete_products", http.MethodPost, "/v1/products/delete", `"ids":[1,2]`,
			map[string]any{"productIds": []any{float64(1), float64(2)}}},
		{"wp_maps.get_product", http.MethodGet, "/v1/products/get/5", "",
			map[string]any{"productId": float64(5)}},
		{"wp_maps.list_products", http.MethodGet, "/v1/products/all", "", map[string]any{}},
		{"wp_maps.create_stores", http.MethodPost, "/v1/stores/save", `"geocoder":"google"`,
			map[string]any{"stores": []any{map[string]any{"name": "S"}}, "geocoder": "google"}},
		{"wp_maps.update_stores", http.MethodPost, "/v1/stores/save", `"data":[{"name":"S"}]`,
			map[string]any{"stores": []any{map[string]any{"name": "S"}}}},
		{"wp_maps.delete_stores", http.MethodPost, "/v1/stores/delete", `"ids":[3]`,
			map[string]any{"storeIds": []any{float64(3)}}},
		{"wp_maps.get_store", http.MethodGet, "/v1/stores/get/7", "",
			map[string]any{"storeId": float64(7)}},
		{"wp_maps.list_stores", http.MethodGet, "/v1/stores/all", "", map[string]any{"language": "en"}},
	}
	for _, check := range checks {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: check.action, Input: check.input, Credentials: wpMapsTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", check.action, err)
		}
		if gotMethod != check.method || gotPath != check.path ||
			!strings.Contains(gotQuery, "access_token=wpmaps-secret") ||
			!strings.Contains(gotQuery, "client_id=wpmaps-client") ||
			(check.body != "" && !strings.Contains(gotBody, check.body)) || out == nil {
			t.Fatalf("%s: method=%s path=%s query=%s body=%s out=%#v", check.action, gotMethod, gotPath, gotQuery, gotBody, out)
		}
		if check.action == "wp_maps.list_stores" && !strings.Contains(gotQuery, "lang=en") {
			t.Fatalf("list_stores query=%s", gotQuery)
		}
	}
}

func TestWpMapsValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWpMapsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"invalid token wpmaps-secret"}`))
	})

	for _, action := range []string{"wp_maps.create_products", "wp_maps.update_products", "wp_maps.delete_products",
		"wp_maps.create_stores", "wp_maps.update_stores", "wp_maps.delete_stores"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Credentials: wpMapsTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	for _, action := range []string{"wp_maps.get_product", "wp_maps.get_store"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Input: map[string]any{"productId": float64(0), "storeId": float64(0)},
			Credentials: wpMapsTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wp_maps.list_products", Credentials: wpMapsTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "wpmaps-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`, `{"apiKey":"wpmaps-secret"}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "wp_maps.list_products", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wp_maps.unknown", Credentials: wpMapsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
