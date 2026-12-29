package security

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const sslmateTestCredentials = `{"apiKey":"sslmate-secret"}`

func newSslmateTestExecutor(t *testing.T, handler http.HandlerFunc) *sslmateCertSpotterExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSslmateCertSpotterAPIExecutor()
	executor.client = server.Client()
	executor.monitoringURL, executor.ctSearchURL = server.URL, server.URL
	return executor
}

func TestSslmateCertSpotterActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action, method, path string
		input                map[string]any
		response             string
	}{
		{
			"sslmate_cert_spotter_api.list_certificate_issuances", http.MethodGet,
			"/issuances?domain=example.com&expand=dns_names&include_subdomains=true",
			map[string]any{"domain": "example.com", "include_subdomains": true, "expand": []any{"dns_names"}},
			`[{"id":"i1"}]`,
		},
		{"sslmate_cert_spotter_api.list_monitored_domains", http.MethodGet, "/monitored_domains", nil, `[{"name":"example.com"}]`},
		{"sslmate_cert_spotter_api.get_monitored_domain", http.MethodGet, "/monitored_domains/example.com", map[string]any{"name": "example.com"}, `{"name":"example.com"}`},
		{"sslmate_cert_spotter_api.upsert_monitored_domain", http.MethodPost, "/monitored_domains/example.com", map[string]any{"name": "example.com", "enabled": false}, `{"name":"example.com","enabled":false}`},
		{"sslmate_cert_spotter_api.delete_monitored_domain", http.MethodDelete, "/monitored_domains/example.com", map[string]any{"name": "example.com"}, ``},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSslmateTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), tc.method, tc.path)
				}
				if r.Header.Get("authorization") != "Bearer sslmate-secret" {
					t.Errorf("authorization = %q", r.Header.Get("authorization"))
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: sslmateTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if out == nil {
				t.Fatalf("output = nil")
			}
		})
	}
}

func TestSslmateCertSpotterValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSslmateTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"sslmate-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sslmate_cert_spotter_api.list_monitored_domains", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sslmate_cert_spotter_api.list_certificate_issuances", Credentials: sslmateTestCredentials, Input: map[string]any{"domain": "https://example.com"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sslmate_cert_spotter_api.list_monitored_domains", Credentials: sslmateTestCredentials})
	if err == nil || strings.Contains(err.Error(), "sslmate-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sslmate_cert_spotter_api.unknown", Credentials: sslmateTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
