package security

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const securitytrailsTestCredentials = `{"apiKey":"securitytrails-secret"}`

func newSecuritytrailsTestExecutor(t *testing.T, handler http.HandlerFunc) *securitytrailsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSecuritytrailsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSecuritytrailsActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, path, wantKey string
		input                 map[string]any
		response              string
	}{
		{"securitytrails.get_domain", "/v1/domain/example.com", "domain", map[string]any{"hostname": "example.com"}, `{"apex_domain":"example.com"}`},
		{"securitytrails.get_subdomains", "/v1/domain/example.com/subdomains", "recordTypeCounts", map[string]any{"hostname": "example.com"}, `{"subdomains":["www"],"record_type_count":{"A":1}}`},
		{"securitytrails.find_associated_domains", "/v1/domain/example.com/associated?page=2", "records", map[string]any{"hostname": "example.com", "page": 2}, `{"records":[{"hostname":"other.com"}]}`},
		{"securitytrails.get_domain_ssl", "/v1/domain/example.com/ssl", "ssl", map[string]any{"hostname": "example.com"}, `{"subject":"example.com"}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSecuritytrailsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.RequestURI(), tc.path)
				}
				if got := r.Header.Get("APIKEY"); got != "securitytrails-secret" {
					t.Errorf("APIKEY = %q", got)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: securitytrailsTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record, ok := out.(map[string]any)
			if !ok || record[tc.wantKey] == nil {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestSecuritytrailsValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSecuritytrailsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"securitytrails-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "securitytrails.get_domain", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "securitytrails.get_domain", Credentials: securitytrailsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "securitytrails.get_domain", Credentials: securitytrailsTestCredentials, Input: map[string]any{"hostname": "https://example.com"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "securitytrails.find_associated_domains", Credentials: securitytrailsTestCredentials, Input: map[string]any{"hostname": "example.com", "page": 0}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "securitytrails.get_domain", Credentials: securitytrailsTestCredentials, Input: map[string]any{"hostname": "example.com"}})
	if err == nil || strings.Contains(err.Error(), "securitytrails-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error = %v, want redacted upstream error", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "securitytrails.unknown", Credentials: securitytrailsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSecuritytrailsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "securitytrails.get_domain", Credentials: securitytrailsTestCredentials, Input: map[string]any{"hostname": "example.com"}})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
