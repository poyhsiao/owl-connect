package finance

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const wooCommerceTestCredential = `{"storeUrl":"https://shop.example.com","consumerKey":"ck_test_key","consumerSecret":"cs_test_secret","wordpressUsername":"admin","wordpressApplicationPassword":"wp-secret"}`

func newWooCommerceTestExecutor(t *testing.T, handler http.HandlerFunc) *woocommerceExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &woocommerceExecutor{client: server.Client(), baseURL: server.URL}
}

func TestWooCommerceActions(t *testing.T) {
	t.Parallel()

	executor := newWooCommerceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/wp-json/wc/v3/") && !strings.HasPrefix(r.URL.Path, "/wp-json/wp/v2/") {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		auth := r.Header.Get("authorization")
		if strings.HasPrefix(r.URL.Path, "/wp-json/wc/v3/") {
			want := woocommerceAuthHeader("ck_test_key", "cs_test_secret")
			if auth != want {
				t.Errorf("authorization = %q, want %q", auth, want)
			}
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/wp-json/wc/v3/products":
			if r.URL.Query().Get("per_page") != "2" || r.URL.Query().Get("on_sale") != "true" {
				t.Errorf("query = %v", r.URL.Query())
			}
			w.Header().Set("x-wp-total", "1")
			w.Header().Set("x-wp-totalpages", "1")
			_, _ = w.Write([]byte(`[{"id":7,"name":"Shirt","regular_price":"19.00","categories":[{"id":3,"name":"Apparel"}],"images":[{"id":4,"src":"https://shop.example.com/i.png"}]}]`))
		case r.Method == http.MethodPost && r.URL.Path == "/wp-json/wc/v3/products":
			if !strings.Contains(r.Header.Get("content-type"), "application/json") {
				t.Errorf("content-type = %q", r.Header.Get("content-type"))
			}
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["name"] != "Hat" || body["regular_price"] != "12.00" {
				t.Errorf("body = %#v", body)
			}
			_, _ = w.Write([]byte(`{"id":8,"name":"Hat","regular_price":"12.00"}`))
		case r.Method == http.MethodPut && r.URL.Path == "/wp-json/wc/v3/products/8":
			_, _ = w.Write([]byte(`{"id":8,"name":"Cap"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/wp-json/wc/v3/orders/42":
			_, _ = w.Write([]byte(`{"id":42,"number":"42","status":"processing","total":"30.00","customer_id":5,"line_items":[{"id":1,"product_id":7,"quantity":1,"total":"30.00"}]}`))
		case r.Method == http.MethodPut && r.URL.Path == "/wp-json/wc/v3/orders/42":
			_, _ = w.Write([]byte(`{"id":42,"status":"completed"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/wp-json/wc/v3/orders/42/notes":
			_, _ = w.Write([]byte(`{"id":9,"note":"packed","customer_note":true}`))
		case r.Method == http.MethodGet && r.URL.Path == "/wp-json/wc/v3/products/7/variations/11":
			_, _ = w.Write([]byte(`{"id":11,"sku":"SHIRT-M","attributes":[{"id":1,"name":"Size","option":"M"}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/wp-json/wp/v2/media":
			if auth != woocommerceAuthHeader("admin", "wp-secret") || r.Header.Get("content-disposition") != `attachment; filename="photo.png"` {
				t.Errorf("upload headers = %q %q", auth, r.Header.Get("content-disposition"))
			}
			_, _ = w.Write([]byte(`{"id":55,"source_url":"https://shop.example.com/photo.png","title":{"rendered":"Photo"}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/wp-json/wp/v2/media/55":
			_, _ = w.Write([]byte(`{"id":55,"source_url":"https://shop.example.com/photo.png","title":{"rendered":"Updated"},"alt_text":"A photo"}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "woocommerce.list_products", Credentials: wooCommerceTestCredential,
		Input: map[string]any{"perPage": 2, "onSale": true},
	})
	if err != nil {
		t.Fatalf("list_products: %v", err)
	}
	products := out.(map[string]any)["products"].([]any)
	if len(products) != 1 || products[0].(map[string]any)["regularPrice"] != "19.00" || out.(map[string]any)["total"] != 1 {
		t.Fatalf("list_products = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "woocommerce.create_product", Credentials: wooCommerceTestCredential,
		Input: map[string]any{"name": "Hat", "regularPrice": "12.00"},
	})
	if err != nil || out.(map[string]any)["id"] != 8 {
		t.Fatalf("create_product = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "woocommerce.update_product", Credentials: wooCommerceTestCredential,
		Input: map[string]any{"productId": 8, "name": "Cap"},
	})
	if err != nil || out.(map[string]any)["name"] != "Cap" {
		t.Fatalf("update_product = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "woocommerce.get_order", Credentials: wooCommerceTestCredential,
		Input: map[string]any{"orderId": 42},
	})
	if err != nil || out.(map[string]any)["customerId"] != 5 {
		t.Fatalf("get_order = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "woocommerce.update_order_status", Credentials: wooCommerceTestCredential,
		Input: map[string]any{"orderId": 42, "status": "completed"},
	})
	if err != nil || out.(map[string]any)["status"] != "completed" {
		t.Fatalf("update_order_status = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "woocommerce.add_order_note", Credentials: wooCommerceTestCredential,
		Input: map[string]any{"orderId": 42, "note": "packed", "customerNote": true},
	})
	if err != nil || out.(map[string]any)["customerNote"] != true {
		t.Fatalf("add_order_note = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "woocommerce.get_product_variation", Credentials: wooCommerceTestCredential,
		Input: map[string]any{"productId": 7, "variationId": 11},
	})
	if err != nil || out.(map[string]any)["sku"] != "SHIRT-M" {
		t.Fatalf("get_product_variation = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "woocommerce.upload_media", Credentials: wooCommerceTestCredential,
		Input: map[string]any{
			"contentBase64": base64.StdEncoding.EncodeToString([]byte("pngdata")),
			"fileName":      "photo.png", "mimeType": "image/png", "title": "Updated", "altText": "A photo",
		},
	})
	if err != nil || out.(map[string]any)["title"] != "Updated" || out.(map[string]any)["metadataUpdated"] != true {
		t.Fatalf("upload_media = %#v, %v", out, err)
	}
}

func TestWooCommerceErrors(t *testing.T) {
	t.Parallel()

	executor := newWooCommerceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"consumer_secret cs_test_secret is invalid"}`))
	})
	for _, credential := range []string{
		``, `not-json`, `{}`,
		`{"storeUrl":"http://shop.example.com","consumerKey":"ck","consumerSecret":"cs"}`,
		`{"storeUrl":"https://shop.example.com","consumerKey":"ck"}`,
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "woocommerce.list_products", Credentials: credential,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", 422)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "woocommerce.get_product", Credentials: wooCommerceTestCredential,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "woocommerce.list_products", Credentials: wooCommerceTestCredential,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	if strings.Contains(err.Error(), "cs_test_secret") {
		t.Fatalf("credential leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "woocommerce.upload_media", Credentials: wooCommerceTestCredential,
		Input: map[string]any{"contentBase64": "aGk=", "fileName": "a.txt", "fileUrl": "https://example.com/a.txt"},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "woocommerce.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
