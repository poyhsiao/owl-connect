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

const shippoTestCredentials = `{"apiKey":"shippo-secret"}`

func newShippoTestExecutor(t *testing.T, handler http.HandlerFunc) *shippoExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewShippoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestShippoActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantBody   map[string]any
		response   string
	}{
		{"shippo.list_addresses", map[string]any{"page": 2}, http.MethodGet, "/addresses/", nil, `{"next":null,"results":[{"object_id":"a1"}]}`},
		{"shippo.create_address", map[string]any{"country": "US", "streetNo": "12"}, http.MethodPost, "/addresses/", map[string]any{"country": "US", "street_no": "12"}, `{"object_id":"a1"}`},
		{"shippo.get_address", map[string]any{"addressId": "a1"}, http.MethodGet, "/addresses/a1/", nil, `{"object_id":"a1"}`},
		{"shippo.validate_address", map[string]any{"addressId": "a1"}, http.MethodGet, "/addresses/a1/validate/", nil, `{"object_id":"a1"}`},
		{"shippo.list_parcels", nil, http.MethodGet, "/parcels/", nil, `{"results":[]}`},
		{"shippo.create_parcel", map[string]any{"weight": "1", "massUnit": "lb", "distanceUnit": "in"}, http.MethodPost, "/parcels/", map[string]any{"weight": "1", "mass_unit": "lb", "distance_unit": "in"}, `{"object_id":"p1"}`},
		{"shippo.get_parcel", map[string]any{"parcelId": "p1"}, http.MethodGet, "/parcels/p1/", nil, `{"object_id":"p1"}`},
		{"shippo.get_tracking_status", map[string]any{"carrier": "ups", "trackingNumber": "1Z999"}, http.MethodGet, "/tracks/ups/1Z999", nil, `{"tracking_number":"1Z999"}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newShippoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.wantMethod || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.wantMethod, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "ShippoToken shippo-secret" {
					t.Errorf("authorization = %q", got)
				}
				if got := r.Header.Get("shippo-api-version"); got != shippoAPIVersion {
					t.Errorf("shippo-api-version = %q", got)
				}
				if tc.action == "shippo.list_addresses" && r.URL.Query().Get("page") != "2" {
					t.Errorf("query = %v", r.URL.Query())
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					for key, want := range tc.wantBody {
						if body[key] != want {
							t.Errorf("body[%s] = %v, want %v", key, body[key], want)
						}
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: shippoTestCredentials, Input: tc.input,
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

func TestShippoValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newShippoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"shippo-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shippo.list_parcels", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shippo.create_address", Credentials: shippoTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shippo.create_parcel", Credentials: shippoTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shippo.list_parcels", Credentials: shippoTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "shippo-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shippo.unknown", Credentials: shippoTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newShippoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shippo.list_parcels", Credentials: shippoTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
