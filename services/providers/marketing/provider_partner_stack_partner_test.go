package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const partnerStackPartnerTestCredentials = `{"apiKey":"psp-secret"}`

func newPartnerStackPartnerTestExecutor(t *testing.T, handler http.HandlerFunc) *partnerStackPartnerExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPartnerStackPartnerExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPartnerStackPartnerActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action, path string
		input        map[string]any
		key          string
	}{
		{"partner_stack_partner.get_marketplace_program", "/marketplace/programs?company_key=C1", map[string]any{"company_key": "C1"}, "id"},
		{"partner_stack_partner.list_marketplace_programs", "/marketplace/programs?limit=5", map[string]any{"limit": 5}, "programs"},
		{"partner_stack_partner.list_partnerships", "/partnerships", nil, "partnerships"},
		{"partner_stack_partner.list_payouts", "/payouts", nil, "payouts"},
		{"partner_stack_partner.list_rewards", "/rewards?status=paid", map[string]any{"status": "paid"}, "rewards"},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newPartnerStackPartnerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.RequestURI(), tc.path)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer psp-secret" {
					t.Errorf("authorization = %q", got)
				}
				_, _ = w.Write([]byte(`{"data":{"items":[],"has_more":false,"id":"P1"}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: partnerStackPartnerTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any)[tc.key]; !ok {
				t.Fatalf("output = %v, want key %q", out, tc.key)
			}
		})
	}
}

func TestPartnerStackPartnerValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newPartnerStackPartnerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"psp-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "partner_stack_partner.list_partnerships", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "partner_stack_partner.get_marketplace_program", Credentials: partnerStackPartnerTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "partner_stack_partner.list_partnerships", Credentials: partnerStackPartnerTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "psp-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "partner_stack_partner.unknown", Credentials: partnerStackPartnerTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
