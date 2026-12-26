package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const shipBobTestCredentials = `{"apiKey":"shipbob-secret"}`

func newShipBobTestExecutor(t *testing.T, handler http.HandlerFunc) *shipBobExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewShipBobExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestShipBobActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		wantRaw  string
		response string
	}{
		{"ship_bob.list_channels", nil, "/channel", "", `{"items":[{"id":1,"name":"Store","scopes":["read"]}]}`},
		{"ship_bob.list_inventory_levels", map[string]any{"pageSize": 25, "inventoryIds": []any{1, 2}}, "/inventory-level", "InventoryIds=1%2C2&PageSize=25", `{"first":null,"last":null,"next":null,"prev":null,"items":[{"inventory_id":7,"sku":"A"}]}`},
		{"ship_bob.get_inventory_level", map[string]any{"inventoryId": 7}, "/inventory-level/7", "", `{"inventory_id":7,"sku":"A"}`},
		{"ship_bob.list_products", map[string]any{"sku": "A", "hasVariants": true}, "/product", "HasVariants=true&SKU=A", `{"items":[{"id":3}]}`},
		{"ship_bob.list_locations", map[string]any{"includeInactive": true}, "/location", "IncludeInactive=true", `[{"id":9,"name":"DC"}]`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newShipBobTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer shipbob-secret" {
					t.Errorf("authorization = %q", got)
				}
				if tc.wantRaw != "" && r.URL.RawQuery != tc.wantRaw {
					t.Errorf("query = %q, want %q", r.URL.RawQuery, tc.wantRaw)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: shipBobTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestShipBobValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newShipBobTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"shipbob-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ship_bob.list_channels", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ship_bob.get_inventory_level", Credentials: shipBobTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ship_bob.list_channels", Credentials: shipBobTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "shipbob-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ship_bob.unknown", Credentials: shipBobTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newShipBobTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ship_bob.list_channels", Credentials: shipBobTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
