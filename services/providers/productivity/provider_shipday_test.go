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

const shipdayTestCredentials = `{"apiKey":"shipday-secret"}`

func newShipdayTestExecutor(t *testing.T, handler http.HandlerFunc) *shipdayExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewShipdayExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestShipdayActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		response   string
	}{
		{"shipday.list_active_orders", nil, http.MethodGet, "/orders", `[{"orderId":1}]`},
		{"shipday.list_carriers", nil, http.MethodGet, "/carriers", `[{"name":"Carrier"}]`},
		{"shipday.get_order", map[string]any{"orderNumber": "A1"}, http.MethodGet, "/orders/A1", `{"orderId":1}`},
		{"shipday.create_order", map[string]any{"orderNumber": "A2"}, http.MethodPost, "/orders", `{"success":true,"response":"ok","orderId":2}`},
		{"shipday.edit_order", map[string]any{"orderId": 2, "name": "New"}, http.MethodPut, "/order/edit/2", `{"success":true}`},
		{"shipday.delete_order", map[string]any{"orderId": 2}, http.MethodDelete, "/orders/2", ``},
		{"shipday.get_order_progress", map[string]any{"trackingId": "T1", "isStaticDataRequired": true}, http.MethodGet, "/order/progress/T1", `{"status":"delivered"}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newShipdayTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.wantMethod || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.wantMethod, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Basic shipday-secret" {
					t.Errorf("authorization = %q", got)
				}
				if tc.action == "shipday.create_order" || tc.action == "shipday.edit_order" {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
				}
				if tc.action == "shipday.get_order_progress" && r.URL.Query().Get("isStaticDataRequired") != "true" {
					t.Errorf("query = %v", r.URL.Query())
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: shipdayTestCredentials, Input: tc.input,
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

func TestShipdayValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newShipdayTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"shipday-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shipday.list_carriers", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shipday.get_order", Credentials: shipdayTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shipday.delete_order", Credentials: shipdayTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shipday.list_carriers", Credentials: shipdayTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "shipday-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shipday.unknown", Credentials: shipdayTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newShipdayTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shipday.list_carriers", Credentials: shipdayTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
