package finance

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestOzonActions(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	var lastPath, lastAPIKey, lastClientID string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastPath = r.URL.Path
		lastAPIKey = r.Header.Get("Api-Key")
		lastClientID = r.Header.Get("Client-Id")
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"message":"denied"}`)
			return
		}
		switch r.URL.Path {
		case "/v1/seller/info":
			_, _ = io.WriteString(w, `{"company":{"name":"Acme"}}`)
		case "/v3/product/list":
			_, _ = io.WriteString(w, `{"result":{"items":[{"product_id":1}]}}`)
		case "/v3/product/info/list":
			_, _ = io.WriteString(w, `{"items":[{"id":1}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	executor := &ozonExecutor{client: server.Client(), apiURL: server.URL}
	credentials := `{"clientId":"client","apiKey":"key"}`
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "ozon.list_products", Input: map[string]any{"limit": float64(10)}, Credentials: credentials})
	if err != nil {
		t.Fatalf("list products: %v", err)
	}
	if lastPath != "/v3/product/list" || lastAPIKey != "key" || lastClientID != "client" {
		t.Fatalf("request = %s %q %q", lastPath, lastAPIKey, lastClientID)
	}
	if out.(map[string]any)["result"].(map[string]any)["items"] == nil {
		t.Fatalf("out = %#v", out)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "ozon.get_product_info", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "ozon.get_product_info",
		Input:       map[string]any{"offer_id": []any{"a", "b"}},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("product info: %v", err)
	}

	status = http.StatusUnauthorized
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "ozon.list_products", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status = http.StatusTooManyRequests
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "ozon.list_products", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")
}

func TestOzonIdentity(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"message":"denied"}`)
			return
		}
		_, _ = io.WriteString(w, `{"company":{"name":"Acme"}}`)
	}))
	t.Cleanup(server.Close)
	executor := &ozonExecutor{client: server.Client(), apiURL: server.URL}
	credentials := `{"clientId":"client","apiKey":"key"}`

	identity, err := executor.QueryIdentity(context.Background(), credentials)
	if err != nil || identity != "ozon:client" {
		t.Fatalf("identity = %q, %v", identity, err)
	}

	status = http.StatusUnauthorized
	_, err = executor.QueryIdentity(context.Background(), credentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}
