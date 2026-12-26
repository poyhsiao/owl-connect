package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const shipengineTestCredentials = `{"apiKey":"shipengine-secret"}`

func newShipengineTestExecutor(t *testing.T, handler http.HandlerFunc) *shipengineExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewShipengineExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestShipengineActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantBody   string
		response   string
	}{
		{"shipengine.list_carriers", nil, http.MethodGet, "/v1/carriers", "", `{"carriers":[{"carrier_id":"ups"}]}`},
		{"shipengine.get_rate", map[string]any{"rateId": "r1"}, http.MethodGet, "/v1/rates/r1", "", `{"rate_id":"r1"}`},
		{"shipengine.validate_addresses", map[string]any{"addresses": []any{map[string]any{"postalCode": "10001"}}}, http.MethodPost, "/v1/addresses/validate", `[{"postal_code":"10001"}]`, `[{"status":"valid"}]`},
		{"shipengine.parse_address", map[string]any{"text": "1 Main St"}, http.MethodPut, "/v1/addresses/recognize", `{"text":"1 Main St"}`, `{"address":{"street1":"1 Main St"}}`},
		{"shipengine.calculate_rates", map[string]any{"shipment": map[string]any{"rateOptions": map[string]any{"carrierIds": []any{"ups"}}}}, http.MethodPost, "/v1/rates", `{"shipment":{"rate_options":{"carrier_ids":["ups"]}}}`, `{"rate_response":{"rates":[]}}`},
		{"shipengine.estimate_rates", map[string]any{"shipment": map[string]any{"packageWeight": 2}}, http.MethodPost, "/v1/rates/estimate", `{"shipment":{"package_weight":2}}`, `[{"carrier_id":"ups"}]`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newShipengineTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.wantMethod || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.wantMethod, tc.wantPath)
				}
				if got := r.Header.Get("API-Key"); got != "shipengine-secret" {
					t.Errorf("API-Key = %q", got)
				}
				if tc.wantBody != "" {
					var got any
					if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
						t.Errorf("decode body: %v", err)
					}
					gotJSON, _ := json.Marshal(got)
					if string(gotJSON) != tc.wantBody {
						t.Errorf("body = %s, want %s", gotJSON, tc.wantBody)
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: shipengineTestCredentials, Input: tc.input,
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

func TestShipengineValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newShipengineTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errors":[{"message":"shipengine-secret rejected"}]}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shipengine.list_carriers", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shipengine.get_rate", Credentials: shipengineTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shipengine.list_carriers", Credentials: shipengineTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "shipengine-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shipengine.unknown", Credentials: shipengineTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newShipengineTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shipengine.list_carriers", Credentials: shipengineTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
