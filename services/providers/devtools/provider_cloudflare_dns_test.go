package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const cloudflare_dnsTestCredentials = `{"accessToken":"test-secret","tokenType":"Bearer"}`

func newCloudflareDnsTestExecutor(t *testing.T, handler http.HandlerFunc) *CloudflareDnsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCloudflareDnsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestCloudflareDnsActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "cloudflare_dns.get_dns_record", input: map[string]any{"dnsRecordId": "sample", "zoneId": "sample"}},
		{action: "cloudflare_dns.get_zone", input: map[string]any{"zoneId": "sample"}},
		{action: "cloudflare_dns.create_dns_record", input: map[string]any{"name": "sample", "type": "sample", "zoneId": "sample"}},
		{action: "cloudflare_dns.delete_dns_record", input: map[string]any{"dnsRecordId": "sample", "zoneId": "sample"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newCloudflareDnsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("authorization") != "Bearer test-secret" {
					t.Errorf("missing auth header: %q", r.Header.Get("authorization"))
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: cloudflare_dnsTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) failed: %v", tc.action, err)
			}
			record, ok := result.(map[string]any)
			if !ok || record["ok"] != true {
				t.Fatalf("Execute(%s) = %#v", tc.action, result)
			}
		})
	}
}

func TestCloudflareDnsValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newCloudflareDnsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "cloudflare_dns.get_dns_record", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "cloudflare_dns.create_dns_record", Credentials: cloudflare_dnsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "cloudflare_dns" + ".unknown", Credentials: cloudflare_dnsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newCloudflareDnsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "cloudflare_dns.get_dns_record", Credentials: cloudflare_dnsTestCredentials, Input: map[string]any{"dnsRecordId": "sample", "zoneId": "sample"}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newCloudflareDnsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "cloudflare_dns.get_dns_record", Credentials: cloudflare_dnsTestCredentials, Input: map[string]any{"dnsRecordId": "sample", "zoneId": "sample"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
