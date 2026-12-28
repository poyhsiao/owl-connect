package productivity

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"testing"
	"time"

	"app/services/contract"
	"app/services/providers/providertest"
)

const coupangCredentials = `{"vendorId":"A00012345","accessKey":"coupang-access","secretKey":"coupang-secret","market":"KR"}`

func newCoupangTestExecutor(t *testing.T, handler http.HandlerFunc) *coupangExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCoupangExecutor()
	executor.client, executor.origin = server.Client(), server.URL
	executor.now = func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) }
	return executor
}

func TestCoupangActions(t *testing.T) {
	t.Parallel()
	var seen []string
	executor := newCoupangTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		auth := r.Header.Get("authorization")
		if !strings.HasPrefix(auth, "CEA algorithm=HmacSHA256, access-key=coupang-access") || r.Header.Get("x-market") != "KR" {
			t.Errorf("auth = %q, market = %q", auth, r.Header.Get("x-market"))
		}
		parts := strings.Split(auth, "signed-date=")
		if len(parts) == 2 {
			signedDate := strings.Split(parts[1], ",")[0]
			mac := hmac.New(sha256.New, []byte("coupang-secret"))
			_, _ = mac.Write([]byte(signedDate + r.Method + r.URL.EscapedPath() + r.URL.RawQuery))
			wantSignature := strings.Split(strings.Split(auth, "signature=")[1], ",")[0]
			if wantSignature != hex.EncodeToString(mac.Sum(nil)) {
				t.Errorf("signature mismatch: got %q", wantSignature)
			}
		}
		switch {
		case r.Method == http.MethodPut:
			_, _ = w.Write([]byte(`{"code":"SUCCESS","message":"ok"}`))
		case strings.HasSuffix(r.URL.Path, "/inventories") || strings.Contains(r.URL.Path, "/seller-products/"):
			_, _ = w.Write([]byte(`{"code":"SUCCESS","message":"ok","data":{"id":1}}`))
		default:
			_, _ = w.Write([]byte(`{"code":"SUCCESS","message":"ok","nextToken":"next","data":[{"id":1}]}`))
		}
	})
	ctx := context.Background()
	for _, tc := range []struct {
		action string
		input  map[string]any
		want   string
	}{
		{"coupang.list_products", nil, "vendorId=A00012345"},
		{"coupang.get_product", map[string]any{"sellerProductId": 42}, "/seller-products/42"},
		{"coupang.get_item_inventory", map[string]any{"vendorItemId": 7}, "/vendor-items/7/inventories"},
		{"coupang.update_item_quantity", map[string]any{"vendorItemId": 7, "quantity": 3}, "PUT /v2/providers/seller_api"},
		{"coupang.update_item_price", map[string]any{"vendorItemId": 7, "price": 1000}, "/prices/1000"},
		{"coupang.list_orders", map[string]any{"createdAtFrom": "2026-01-01", "createdAtTo": "2026-01-02", "status": "READY"}, "ordersheets"},
		{"coupang.get_order", map[string]any{"orderId": 99}, "/99/ordersheets"},
		{"coupang.list_return_requests", map[string]any{"createdAtFrom": "2026-01-01", "createdAtTo": "2026-01-02", "status": "READY"}, "returnRequests"},
	} {
		out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: tc.action, Credentials: coupangCredentials, Input: tc.input})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if out.(map[string]any)["code"] != "SUCCESS" {
			t.Fatalf("%s output = %#v", tc.action, out)
		}
		if tc.action == "coupang.list_products" && out.(map[string]any)["nextToken"] != "next" {
			t.Fatalf("list_products = %#v", out)
		}
		if !strings.Contains(seen[len(seen)-1], tc.want) {
			t.Fatalf("%s request = %q, want %q", tc.action, seen[len(seen)-1], tc.want)
		}
	}
}

func TestCoupangErrors(t *testing.T) {
	t.Parallel()
	executor := newCoupangTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":"ERROR","message":"coupang-secret rejected"}`))
	})
	ctx := context.Background()
	_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "coupang.list_products", Credentials: coupangCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "coupang-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, tc := range []struct {
		credentials string
		action      string
		input       map[string]any
		code        string
	}{
		{"", "coupang.list_products", nil, contract.ErrCredentialInvalid.Code},
		{`{"vendorId":"A","accessKey":"a","secretKey":"s","market":"XX"}`, "coupang.list_products", nil, contract.ErrCredentialInvalid.Code},
		{coupangCredentials, "coupang.get_product", map[string]any{}, contract.ErrInvalidInput.Code},
		{coupangCredentials, "coupang.update_item_price", map[string]any{"vendorItemId": 7, "price": 1005}, contract.ErrInvalidInput.Code},
		{coupangCredentials, "coupang.update_item_price", map[string]any{"vendorItemId": 7, "price": 1000, "apMinSalePrice": 500}, contract.ErrInvalidInput.Code},
		{coupangCredentials, "coupang.list_return_requests", map[string]any{"createdAtFrom": "a", "createdAtTo": "b", "status": "READY", "searchType": "timeFrame", "nextToken": "x"}, contract.ErrInvalidInput.Code},
		{coupangCredentials, "coupang.unknown", nil, contract.ErrActionNotFound.Code},
	} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: tc.action, Credentials: tc.credentials, Input: tc.input})
		providertest.AssertRuntimeCode(t, err, tc.code)
	}
}
