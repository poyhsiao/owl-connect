package security

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const nextDNSTestCredentials = `{"apiKey":"nextdns-secret"}`

func newNextDNSTestExecutor(t *testing.T, handler http.HandlerFunc) *nextDNSExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNextDNSExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestNextDNActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  string
		output string
	}{
		{"next_dns.list_profiles", nil, "/profiles", "", `{"data":[{"id":"p1"}]}`},
		{"next_dns.get_profile", map[string]any{"profileId": "p1"}, "/profiles/p1", "", `{"data":{"id":"p1","name":"Home"}}`},
		{"next_dns.get_logs", map[string]any{"profileId": "p1", "limit": 10, "status": "blocked"}, "/profiles/p1/logs", "limit=10&status=blocked", `{"data":[],"meta":{}}`},
		{"next_dns.get_analytics_domains", map[string]any{"profileId": "p1", "from": "2026-01-01", "root": "example.com"}, "/profiles/p1/analytics/domains", "from=2026-01-01&root=example.com", `{"data":[]}`},
		{"next_dns.get_analytics_devices", map[string]any{"profileId": "p1", "device": "d1"}, "/profiles/p1/analytics/devices", "device=d1", `{"data":[]}`},
		{"next_dns.get_analytics_status", map[string]any{"profileId": "p1"}, "/profiles/p1/analytics/status", "", `{"data":[]}`},
		{"next_dns.get_analytics_reasons", map[string]any{"profileId": "p1"}, "/profiles/p1/analytics/reasons", "", `{"data":[]}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newNextDNSTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != http.MethodGet || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("%s %s?%s, want GET %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.path, tc.query)
				}
				if r.Header.Get("X-Api-Key") != "nextdns-secret" {
					t.Errorf("missing X-Api-Key header")
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.output))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: nextDNSTestCredentials,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called || out == nil {
				t.Fatal("upstream not called or nil output")
			}
		})
	}
}

func TestNextDNSValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newNextDNSTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"nextdns-secret rejected"}`))
	})

	for _, action := range []string{"next_dns.get_profile", "next_dns.get_logs", "next_dns.get_analytics_domains"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Credentials: nextDNSTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "next_dns.list_profiles", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "next_dns.list_profiles", Credentials: nextDNSTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "nextdns-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "next_dns.unknown", Credentials: nextDNSTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newNextDNSTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "next_dns.list_profiles", Credentials: nextDNSTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
