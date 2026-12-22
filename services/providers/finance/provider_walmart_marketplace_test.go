package finance

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestWalmartMarketplaceActions(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	var lastPath, lastQuery, lastBody, accessToken, serviceName string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		lastBody = string(raw)
		if r.URL.Path == "/v3/token" {
			if user, pass, ok := r.BasicAuth(); !ok || user != "id" || pass != "secret" {
				t.Errorf("basic auth = %q, %q, %v", user, pass, ok)
			}
			serviceName = r.Header.Get("WM_SVC.NAME")
			_, _ = io.WriteString(w, `{"access_token":"token"}`)
			return
		}
		lastPath, lastQuery = r.URL.Path, r.URL.RawQuery
		accessToken = r.Header.Get("WM_SEC.ACCESS_TOKEN")
		serviceName = r.Header.Get("WM_SVC.NAME")
		if r.Header.Get("WM_QOS.CORRELATION_ID") == "" {
			t.Error("correlation id missing")
		}
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"errors":[{"code":"E1","field":"sku","description":"bad sku"}]}`)
			return
		}
		switch {
		case r.URL.Path == "/v3/items":
			_, _ = io.WriteString(w, `{"ItemResponse":[{"sku":"a"}],"totalItems":1,"nextCursor":"abc"}`)
		case strings.HasPrefix(r.URL.Path, "/v3/items/"):
			_, _ = io.WriteString(w, `{"sku":"a","productName":"item"}`)
		case r.URL.Path == "/v3/orders":
			_, _ = io.WriteString(w, `{"list":{"meta":{"totalCount":1},"elements":{"order":[{"purchaseOrderId":"o1"}]}}}`)
		case strings.HasPrefix(r.URL.Path, "/v3/orders/"):
			_, _ = io.WriteString(w, `{"order":{"purchaseOrderId":"o1"}}`)
		case r.URL.Path == "/v3/inventory" && r.Method == http.MethodPut:
			_, _ = io.WriteString(w, `{"sku":"s","quantity":{"amount":4}}`)
		case r.URL.Path == "/v3/inventory":
			_, _ = io.WriteString(w, `{"sku":"s","quantity":{"amount":3}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	executor := &walmartMarketplaceExecutor{client: server.Client(), apiURL: server.URL}
	credentials := `{"clientId":"id","clientSecret":"secret"}`
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "walmart_marketplace.list_items",
		Input:       map[string]any{"limit": float64(5), "sku": "a"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list items: %v", err)
	}
	if lastPath != "/v3/items" || lastQuery != "limit=5&sku=a" || accessToken != "token" || serviceName != walmartMarketplaceService {
		t.Fatalf("request = %s?%s token=%q service=%q", lastPath, lastQuery, accessToken, serviceName)
	}
	record := out.(map[string]any)
	if record["totalItems"] != float64(1) || record["nextCursor"] != "abc" {
		t.Fatalf("out = %#v", out)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "walmart_marketplace.get_item",
		Input:       map[string]any{"productId": "P1", "productIdType": "SKU"},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("get item: %v", err)
	}
	if lastPath != "/v3/items/P1" || lastQuery != "productIdType=SKU" {
		t.Fatalf("request = %s?%s", lastPath, lastQuery)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "walmart_marketplace.list_orders",
		Input:       map[string]any{"status": "Created", "limit": float64(2)},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("list orders: %v", err)
	}
	if lastPath != "/v3/orders" || lastQuery != "limit=2&status=Created" {
		t.Fatalf("request = %s?%s", lastPath, lastQuery)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "walmart_marketplace.update_inventory",
		Input:       map[string]any{"sku": "s", "amount": float64(4)},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("update inventory: %v", err)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(lastBody), &body); err != nil {
		t.Fatalf("body: %v", err)
	}
	quantity := body["quantity"].(map[string]any)
	if body["sku"] != "s" || quantity["unit"] != "EACH" || quantity["amount"] != float64(4) {
		t.Fatalf("body = %#v", body)
	}

	status = http.StatusBadRequest
	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "walmart_marketplace.get_inventory",
		Input:       map[string]any{"sku": "s"},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	if err == nil || err.Error() != "E1 sku: bad sku" {
		t.Fatalf("err = %v", err)
	}
}

func TestWalmartMarketplaceCursorAndValidation(t *testing.T) {
	t.Parallel()
	executor := NewWalmartMarketplaceExecutor()
	credentials := `{"clientId":"id","clientSecret":"secret"}`
	tests := []struct {
		action string
		input  map[string]any
	}{
		{"walmart_marketplace.list_items", map[string]any{"nextCursor": "abc", "offset": float64(1)}},
		{"walmart_marketplace.list_orders", map[string]any{"nextCursor": "abc"}},
		{"walmart_marketplace.list_orders", map[string]any{"nextCursor": "?limit=5", "status": "Created"}},
		{"walmart_marketplace.update_inventory", map[string]any{"sku": "s", "amount": float64(-1)}},
		{"walmart_marketplace.get_inventory", map[string]any{}},
	}
	for _, tt := range tests {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: tt.action, Input: tt.input, Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
}

func TestWalmartMarketplaceIdentityAndErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v3/token" && status == http.StatusOK {
			_, _ = io.WriteString(w, `{"access_token":"token"}`)
			return
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"message":"denied"}`)
	}))
	t.Cleanup(server.Close)
	executor := &walmartMarketplaceExecutor{client: server.Client(), apiURL: server.URL}
	credentials := `{"clientId":"id","clientSecret":"secret"}`

	identity, err := executor.QueryIdentity(context.Background(), credentials)
	if err != nil || identity != "walmart_marketplace:id" {
		t.Fatalf("identity = %q, %v", identity, err)
	}

	status = http.StatusUnauthorized
	_, err = executor.QueryIdentity(context.Background(), credentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	status = http.StatusTooManyRequests
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "walmart_marketplace.get_inventory", Input: map[string]any{"sku": "s"}, Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "rate_limited")
}
