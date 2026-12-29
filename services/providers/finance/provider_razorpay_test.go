package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const razorpayTestCredentials = `{"apiKey":"razorpay-secret","keyId":"rzp_test_key"}`

func newRazorpayTestExecutor(t *testing.T, handler http.HandlerFunc) *razorpayExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRazorpayExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestRazorpayActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		key    string
		list   bool
	}{
		{"razorpay.create_order", map[string]any{"amount": 500, "currency": "INR"}, http.MethodPost, "/orders", "order", false},
		{"razorpay.list_orders", map[string]any{"expand": []any{"payments"}}, http.MethodGet, "/orders", "orders", true},
		{"razorpay.get_order", map[string]any{"orderId": "order_1"}, http.MethodGet, "/orders/order_1", "order", false},
		{"razorpay.get_payment", map[string]any{"paymentId": "pay_1"}, http.MethodGet, "/payments/pay_1", "payment", false},
		{"razorpay.list_payments", map[string]any{"count": 2}, http.MethodGet, "/payments", "payments", true},
		{"razorpay.create_refund", map[string]any{"paymentId": "pay_1", "amount": 100}, http.MethodPost, "/payments/pay_1/refund", "refund", false},
	}

	for _, tc := range cases {
		executor := newRazorpayTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != tc.method || r.URL.Path != tc.path {
				t.Errorf("%s: got %s %s, want %s %s", tc.action, r.Method, r.URL.Path, tc.method, tc.path)
			}
			if !strings.HasPrefix(r.Header.Get("Authorization"), "Basic ") {
				t.Errorf("%s: missing basic auth", tc.action)
			}
			if tc.action == "razorpay.create_order" {
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				if body["amount"] != float64(500) || body["currency"] != "INR" {
					t.Errorf("create_order body = %#v", body)
				}
			}
			if tc.action == "razorpay.list_orders" && r.URL.Query().Get("expand[]") != "payments" {
				t.Errorf("expand[] = %q", r.URL.Query().Get("expand[]"))
			}
			w.Header().Set("content-type", "application/json")
			if tc.list {
				_, _ = w.Write([]byte(`{"items":[{"id":"x"}]}`))
			} else {
				_, _ = w.Write([]byte(`{"id":"x","entity":"order"}`))
			}
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: razorpayTestCredentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		record, ok := out.(map[string]any)
		if !ok {
			t.Fatalf("%s: unexpected output %#v", tc.action, out)
		}
		if _, ok := record[tc.key]; !ok {
			t.Fatalf("%s: missing %s in %#v", tc.action, tc.key, out)
		}
	}
}

func TestRazorpayValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRazorpayTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/orders" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"description":"invalid razorpay-secret"}}`))
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"description":"slow down"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "razorpay.list_orders", Credentials: `{}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "razorpay.create_order", Credentials: razorpayTestCredentials, Input: map[string]any{"amount": 500}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "razorpay.list_orders", Credentials: razorpayTestCredentials, Input: map[string]any{"authorized": 2}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "razorpay.list_orders", Credentials: razorpayTestCredentials})
	if err == nil || strings.Contains(err.Error(), "razorpay-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "razorpay.unknown", Credentials: razorpayTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
