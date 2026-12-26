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

const megaventoryTestCredentials = `{"apiKey":"mv-secret"}`

func TestMegaventoryExecutorActions(t *testing.T) {
	t.Parallel()

	var lastRequest *http.Request
	var lastBody string
	status := http.StatusOK
	body := `{"ResponseStatus":{"ErrorCode":"0","Message":"OK"}}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastRequest = r
		raw, _ := io.ReadAll(r.Body)
		lastBody = string(raw)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewMegaventoryExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	execute := func(action string, credentials string, input map[string]any) (any, error) {
		t.Helper()

		return executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: credentials,
		})
	}

	status, body = http.StatusOK, `{"ResponseStatus":{"ErrorCode":"0","Message":"OK"},"mvProducts":[{"ProductSKU":"SKU1"}]}`
	out, err := execute("megaventory.list_products", megaventoryTestCredentials, map[string]any{"returnTopNRecords": 10})
	if err != nil {
		t.Fatalf("list_products: %v", err)
	}
	if lastRequest.Method != http.MethodPost || lastRequest.URL.Path != "/Product/ProductGet" || !strings.Contains(lastBody, `"APIKEY":"mv-secret"`) {
		t.Fatalf("list_products request = %s %s %s", lastRequest.Method, lastRequest.URL.Path, lastBody)
	}
	result, _ := out.(map[string]any)
	if len(result["products"].([]any)) != 1 || result["responseStatus"].(map[string]any)["ErrorCode"] != "0" {
		t.Fatalf("list_products = %#v", result)
	}

	cases := []struct {
		action, path, key, outKey string
	}{
		{"megaventory.list_supplier_clients", "/SupplierClient/SupplierClientGet", "mvSupplierClients", "supplierClients"},
		{"megaventory.list_inventory_locations", "/InventoryLocation/InventoryLocationGet", "mvInventoryLocations", "inventoryLocations"},
		{"megaventory.list_document_types", "/DocumentType/DocumentTypeGet", "mvDocumentTypes", "documentTypes"},
		{"megaventory.list_sales_orders", "/SalesOrder/SalesOrderGet", "mvSalesOrders", "salesOrders"},
		{"megaventory.list_purchase_orders", "/PurchaseOrder/PurchaseOrderGet", "mvPurchaseOrders", "purchaseOrders"},
	}
	for _, tc := range cases {
		body = `{"ResponseStatus":{"ErrorCode":"0","Message":"OK"},"` + tc.key + `":[{"id":1}]}`
		if _, err := execute(tc.action, megaventoryTestCredentials, nil); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if lastRequest.URL.Path != tc.path {
			t.Fatalf("%s path = %s", tc.action, lastRequest.URL.Path)
		}
	}

	body = `{"ResponseStatus":{"ErrorCode":"0"},"mvProduct":{"ProductSKU":"SKU2"}}`
	out, err = execute("megaventory.upsert_product", megaventoryTestCredentials, map[string]any{
		"productSku": "SKU2", "productDescription": "desc",
	})
	if err != nil {
		t.Fatalf("upsert_product: %v", err)
	}
	if lastRequest.URL.Path != "/Product/ProductUpdate" || !strings.Contains(lastBody, `"mvRecordAction":"InsertOrUpdateNonEmptyFields"`) {
		t.Fatalf("upsert_product = %s %s", lastRequest.URL.Path, lastBody)
	}
	result, _ = out.(map[string]any)
	if result["product"].(map[string]any)["ProductSKU"] != "SKU2" {
		t.Fatalf("upsert_product = %#v", result)
	}

	body = `{"ResponseStatus":{"ErrorCode":"0"},"mvSalesOrder":{"SalesOrderID":3},"entityID":3}`
	out, err = execute("megaventory.upsert_sales_order", megaventoryTestCredentials, map[string]any{
		"orderTypeId": 1, "clientId": 2, "inventoryLocationId": 3, "status": "New",
		"details": []any{map[string]any{"productSku": "SKU2", "quantity": 2}},
	})
	if err != nil {
		t.Fatalf("upsert_sales_order: %v", err)
	}
	if lastRequest.URL.Path != "/SalesOrder/SalesOrderUpdate" || !strings.Contains(lastBody, `"SalesOrderRowProductSKU":"SKU2"`) {
		t.Fatalf("upsert_sales_order = %s %s", lastRequest.URL.Path, lastBody)
	}
	result, _ = out.(map[string]any)
	if result["entityId"] != 3 {
		t.Fatalf("upsert_sales_order = %#v", result)
	}

	body = `{"ResponseStatus":{"ErrorCode":"0"},"mvPurchaseOrder":{"PurchaseOrderID":4}}`
	if _, err := execute("megaventory.upsert_purchase_order", megaventoryTestCredentials, map[string]any{
		"orderTypeId": 1, "supplierId": 2, "inventoryLocationId": 3, "status": "New",
		"details": []any{map[string]any{"productSku": "SKU2", "quantity": 1}},
	}); err != nil {
		t.Fatalf("upsert_purchase_order: %v", err)
	}
	if lastRequest.URL.Path != "/PurchaseOrder/PurchaseOrderUpdate" {
		t.Fatalf("upsert_purchase_order path = %s", lastRequest.URL.Path)
	}

	status, body = http.StatusOK, `{"ResponseStatus":{"ErrorCode":"2","Message":"Invalid APIKEY mv-secret"}}`
	_, err = execute("megaventory.list_products", megaventoryTestCredentials, nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "mv-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	status, body = http.StatusTooManyRequests, `{"ResponseStatus":{"ErrorCode":"99","Message":"throttled"}}`
	_, err = execute("megaventory.list_products", megaventoryTestCredentials, nil)
	providertest.AssertRuntimeCode(t, err, "rate_limited")
	_, err = execute("megaventory.list_products", `{}`, nil)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = execute("megaventory.upsert_product", megaventoryTestCredentials, nil)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = execute("megaventory.upsert_sales_order", megaventoryTestCredentials, map[string]any{
		"orderTypeId": 1, "details": []any{"bad"},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}
