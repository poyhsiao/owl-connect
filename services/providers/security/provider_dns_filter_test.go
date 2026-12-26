package security

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const dnsFilterTestCredentials = `{"apiKey":"dns-secret"}`

func newDnsFilterTestExecutor(t *testing.T, handler http.HandlerFunc) *dnsFilterExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &dnsFilterExecutor{client: server.Client(), baseURL: server.URL}
}

func TestDnsFilterActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		action   string
		path     string
		input    map[string]any
		response string
		wantKey  string
	}{
		{"dns_filter.get_current_user", "/v1/current_user", map[string]any{}, `{"data":{"id":"1"}}`, "user"},
		{"dns_filter.list_categories", "/v1/categories", map[string]any{"page_size": 10}, `{"data":[{"id":"1"}]}`, "items"},
		{"dns_filter.get_category", "/v1/categories/cat%2F1", map[string]any{"id": "cat/1"}, `{"data":{"id":"1"}}`, "item"},
		{"dns_filter.list_application_categories", "/v1/application_categories", map[string]any{}, `{"data":[]}`, "items"},
		{"dns_filter.list_applications", "/v1/applications", map[string]any{"category_ids": []any{1}}, `{"data":[]}`, "items"},
		{"dns_filter.list_policies", "/v1/policies", map[string]any{"include_global_policies": true}, `{"data":[]}`, "items"},
		{"dns_filter.list_networks", "/v1/networks", map[string]any{"search": "office"}, `{"data":[],"included":[]}`, "items"},
		{"dns_filter.list_ip_addresses", "/v1/ip_addresses", map[string]any{"search": "1.2"}, `{"data":[]}`, "items"},
		{"dns_filter.get_my_ip", "/v1/ip_addresses/myip", map[string]any{}, `{"myip":"203.0.113.1"}`, "ip"},
	}
	for _, test := range tests {
		t.Run(test.action, func(t *testing.T) {
			t.Parallel()

			executor := newDnsFilterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.EscapedPath() != test.path {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.EscapedPath(), test.path)
				}
				if got := r.Header.Get("Authorization"); got != "dns-secret" {
					t.Errorf("Authorization = %q", got)
				}
				_, _ = io.WriteString(w, test.response)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Credentials: dnsFilterTestCredentials, Input: test.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			if _, ok := out.(map[string]any)[test.wantKey]; !ok {
				t.Errorf("output = %#v, want key %q", out, test.wantKey)
			}
		})
	}
}

func TestDnsFilterValidationCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newDnsFilterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, `{"error":{"message":"busy dns-secret"}}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dns_filter.get_current_user", Credentials: dnsFilterTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "dns-secret") {
		t.Errorf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dns_filter.get_category", Credentials: dnsFilterTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dns_filter.get_current_user", Credentials: "",
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
}
