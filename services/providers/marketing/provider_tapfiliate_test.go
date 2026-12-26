package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const tapfiliateTestCredentials = `{"apiKey":"tapf-secret"}`

func newTapfiliateTestExecutor(t *testing.T, handler http.HandlerFunc) *tapfiliateExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTapfiliateExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTapfiliateActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action   string
		input    map[string]any
		method   string
		wantPath string
		response string
	}{
		{action: "tapfiliate.list_affiliates", method: http.MethodGet, wantPath: "/affiliates/", response: `[{"id":1}]`},
		{action: "tapfiliate.get_affiliate", input: map[string]any{"affiliate_id": "1"}, method: http.MethodGet, wantPath: "/affiliates/1/", response: `{"id":1}`},
		{action: "tapfiliate.create_affiliate", input: map[string]any{"firstname": "A", "lastname": "B", "email": "a@b.com"}, method: http.MethodPost, wantPath: "/affiliates/", response: `{"id":1}`},
		{action: "tapfiliate.list_conversions", method: http.MethodGet, wantPath: "/conversions/", response: `[]`},
		{action: "tapfiliate.create_conversion", input: map[string]any{"amount": 10}, method: http.MethodPost, wantPath: "/conversions/", response: `{"id":2}`},
		{action: "tapfiliate.list_commissions", method: http.MethodGet, wantPath: "/commissions/", response: `[]`},
		{action: "tapfiliate.list_programs", method: http.MethodGet, wantPath: "/programs/", response: `[]`},
		{action: "tapfiliate.list_affiliate_groups", method: http.MethodGet, wantPath: "/affiliate-groups/", response: `[]`},
		{action: "tapfiliate.create_affiliate_group", input: map[string]any{"title": "VIP"}, method: http.MethodPost, wantPath: "/affiliate-groups/", response: `{"id":3}`},
		{action: "tapfiliate.list_clicks", method: http.MethodGet, wantPath: "/clicks/", response: `[]`},
		{action: "tapfiliate.create_click", input: map[string]any{"referral_code": "ABC"}, method: http.MethodPost, wantPath: "/clicks/", response: `{"id":4}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTapfiliateTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.wantPath)
				}
				if got := r.Header.Get("X-Api-Key"); got != "tapf-secret" {
					t.Errorf("X-Api-Key = %q", got)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: tapfiliateTestCredentials, Input: tc.input,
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

func TestTapfiliateValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newTapfiliateTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"tapf-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tapfiliate.list_affiliates", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tapfiliate.get_affiliate", Credentials: tapfiliateTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tapfiliate.create_affiliate", Credentials: tapfiliateTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tapfiliate.list_affiliates", Credentials: tapfiliateTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tapf-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tapfiliate.unknown", Credentials: tapfiliateTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
