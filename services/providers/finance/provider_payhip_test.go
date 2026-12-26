package finance

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const payhipTestCredentials = `{"apiKey":"payhip-secret"}`

func newPayhipTestExecutor(t *testing.T, handler http.HandlerFunc) *payhipExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPayhipExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPayhipActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action, method, path string
		input                map[string]any
		header               string
		body                 string
	}{
		{"payhip.list_coupons", http.MethodGet, "/coupons?page=2", map[string]any{"page": 2}, "payhip-api-key", ""},
		{"payhip.get_coupon", http.MethodGet, "/coupons/7", map[string]any{"couponId": 7}, "payhip-api-key", ""},
		{"payhip.create_coupon", http.MethodPost, "/coupons", map[string]any{"code": "SAVE", "couponType": "percentage", "percentOff": 10}, "payhip-api-key", "coupon_type=percentage"},
		{"payhip.update_coupon", http.MethodPut, "/coupons/7", map[string]any{"couponId": 7, "code": "SAVE", "couponType": "fixed", "amountOff": 5}, "payhip-api-key", "amount_off=5"},
		{"payhip.delete_coupon", http.MethodDelete, "/coupons/7", map[string]any{"couponId": 7}, "payhip-api-key", ""},
		{"payhip.verify_license", http.MethodPost, "/license/verify", map[string]any{"productSecretKey": "prod-secret", "licenseKey": "LIC1"}, "product-secret-key", "license_key=LIC1"},
		{"payhip.enable_license", http.MethodPost, "/license/enable", map[string]any{"productSecretKey": "prod-secret", "licenseKey": "LIC1"}, "product-secret-key", ""},
		{"payhip.disable_license", http.MethodPost, "/license/disable", map[string]any{"productSecretKey": "prod-secret", "licenseKey": "LIC1"}, "product-secret-key", ""},
		{"payhip.decrease_license_uses", http.MethodPost, "/license/decrease", map[string]any{"productSecretKey": "prod-secret", "licenseKey": "LIC1"}, "product-secret-key", ""},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newPayhipTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), tc.method, tc.path)
				}
				wantSecret := "payhip-secret"
				if tc.header == "product-secret-key" {
					wantSecret = "prod-secret"
				}
				if got := r.Header.Get(tc.header); got != wantSecret {
					t.Errorf("%s = %q, want %q", tc.header, got, wantSecret)
				}
				if tc.body != "" {
					body := make([]byte, r.ContentLength)
					_, _ = r.Body.Read(body)
					if !strings.Contains(string(body), tc.body) {
						t.Errorf("body = %q, want substring %q", body, tc.body)
					}
				}
				_, _ = w.Write([]byte(`{"data":{"id":7},"coupons":[]}`))
			})
			if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: payhipTestCredentials, Input: tc.input,
			}); err != nil {
				t.Fatalf("Execute: %v", err)
			}
		})
	}
}

func TestPayhipValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newPayhipTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"payhip-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "payhip.list_coupons", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "payhip.create_coupon", Credentials: payhipTestCredentials, Input: map[string]any{"code": "SAVE", "couponType": "percentage"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "payhip.list_coupons", Credentials: payhipTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "payhip-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "payhip.unknown", Credentials: payhipTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
