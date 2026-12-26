package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const shipStationTestCredentials = `{"apiKey":"shipstation-secret"}`

func newShipStationTestExecutor(t *testing.T, handler http.HandlerFunc) *shipStationExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewShipStationExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestShipStationActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		wantRaw  string
		response string
	}{
		{"ship_station.list_inventory_levels", map[string]any{"sku": "A", "limit": 10}, "/v2/inventory", "limit=10&sku=A", `{"inventory":[{"sku":"A"}]}`},
		{"ship_station.list_inventory_warehouses", nil, "/v2/inventory_warehouses", "", `{"inventory_warehouses":[{"warehouse_id":1}]}`},
		{"ship_station.list_purchase_orders", map[string]any{"orderNumber": "PO1"}, "/v2/purchase_orders", "order_number=PO1", `{"purchase_orders":[{"id":1}],"total":1,"links":{"next":{"href":"https://api.shipstation.com/v2/purchase_orders?cursor=abc"}}}`},
		{"ship_station.get_purchase_order", map[string]any{"purchaseOrderId": "PO1"}, "/v2/purchase_orders/PO1", "", `{"id":1,"order_number":"PO1"}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newShipStationTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("API-Key"); got != "shipstation-secret" {
					t.Errorf("API-Key = %q", got)
				}
				if tc.wantRaw != "" && r.URL.RawQuery != tc.wantRaw {
					t.Errorf("query = %q, want %q", r.URL.RawQuery, tc.wantRaw)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: shipStationTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if tc.action == "ship_station.list_purchase_orders" && record["nextCursor"] != "abc" {
				t.Errorf("nextCursor = %v, want abc", record["nextCursor"])
			}
		})
	}
}

func TestShipStationValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newShipStationTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"shipstation-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ship_station.list_inventory_warehouses", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ship_station.get_purchase_order", Credentials: shipStationTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ship_station.list_inventory_warehouses", Credentials: shipStationTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "shipstation-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ship_station.unknown", Credentials: shipStationTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newShipStationTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ship_station.list_inventory_warehouses", Credentials: shipStationTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
