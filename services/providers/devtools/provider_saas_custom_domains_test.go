package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const saasCustomDomainsTestCredentials = `{"apiKey":"scd-secret"}`

func newSaasCustomDomainsTestExecutor(t *testing.T, handler http.HandlerFunc) *saasCustomDomainsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSaasCustomDomainsExecutor()
	executor.baseURL = server.URL
	return executor
}

func TestSaasCustomDomainsActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantForm   map[string]string
		response   string
	}{
		{
			action: "saas_custom_domains.list_accounts", wantMethod: http.MethodGet,
			wantPath: "/accounts", response: `[{"uuid":"acc1","name":"Acme"}]`,
		},
		{
			action:     "saas_custom_domains.create_upstream",
			input:      map[string]any{"account_uuid": "acc1", "host": "app.example.com", "tls": true},
			wantMethod: http.MethodPost, wantPath: "/accounts/acc1/upstreams",
			wantForm: map[string]string{"host": "app.example.com", "tls": "true"},
			response: `{"uuid":"up1","host":"app.example.com"}`,
		},
		{
			action:     "saas_custom_domains.create_custom_domain",
			input:      map[string]any{"account_uuid": "acc1", "upstream_uuid": "up1", "host": "www.example.com"},
			wantMethod: http.MethodPost, wantPath: "/accounts/acc1/upstreams/up1/custom_domains",
			wantForm: map[string]string{"host": "www.example.com"},
			response: `{"uuid":"dom1","host":"www.example.com"}`,
		},
		{
			action:     "saas_custom_domains.verify_custom_domain_dns_records",
			input:      map[string]any{"account_uuid": "acc1", "upstream_uuid": "up1", "domain_uuid": "dom1"},
			wantMethod: http.MethodPost, wantPath: "/accounts/acc1/upstreams/up1/custom_domains/dom1/verify_dns_records",
			response: `{"message":"ok","dns_status":"verified","host":"www.example.com"}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSaasCustomDomainsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.wantMethod || r.URL.Path != tc.wantPath || r.Header.Get("Authorization") != "Bearer scd-secret" {
					t.Errorf("request = %s %s auth=%q", r.Method, r.URL.Path, r.Header.Get("Authorization"))
				}
				if len(tc.wantForm) > 0 {
					if err := r.ParseForm(); err != nil {
						t.Errorf("parse form: %v", err)
					}
					for key, want := range tc.wantForm {
						if got := r.Form.Get(key); got != want {
							t.Errorf("form[%s] = %q, want %q", key, got, want)
						}
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: saasCustomDomainsTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result := out.(map[string]any)
			switch tc.action {
			case "saas_custom_domains.list_accounts":
				if len(result["accounts"].([]any)) != 1 {
					t.Fatalf("unexpected accounts: %v", result)
				}
			case "saas_custom_domains.verify_custom_domain_dns_records":
				if result["dns_status"] != "verified" {
					t.Fatalf("unexpected DNS status: %v", result)
				}
			default:
				if len(result) == 0 {
					t.Fatalf("empty result")
				}
			}
		})
	}
}

func TestSaasCustomDomainsValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSaasCustomDomainsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"scd-secret throttled"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "saas_custom_domains.list_accounts", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "saas_custom_domains.get_upstream", Credentials: saasCustomDomainsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "saas_custom_domains.list_accounts", Credentials: saasCustomDomainsTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "scd-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "saas_custom_domains.unknown", Credentials: saasCustomDomainsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
