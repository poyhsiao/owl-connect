package comms

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const mxToolboxTestCredentials = `{"apiKey":"mxt-secret"}`

func newMxToolboxTestExecutor(t *testing.T, handler http.HandlerFunc) *mxToolboxExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMxToolboxExecutor()
	executor.client = server.Client()
	executor.lookupBaseURL, executor.accountBaseURL = server.URL, server.URL

	return executor
}

func TestMxToolboxActions(t *testing.T) {
	t.Parallel()

	var gotMethod, gotPath, gotAuth string
	executor := newMxToolboxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotAuth = r.Method, r.URL.Path, r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"UID":"1","Command":"mx"}`)
	})

	cases := []struct {
		action, path string
		input        map[string]any
	}{
		{"mx_toolbox.lookup_bimi_record", "/api/v1/lookup/bimi/example.com", map[string]any{"domain": "example.com"}},
		{"mx_toolbox.lookup_blacklist", "/api/v1/lookup/blacklist/1.2.3.4", map[string]any{"domain_or_ip": "1.2.3.4"}},
		{"mx_toolbox.lookup_dkim", "/api/v1/lookup/dkim/example.com", map[string]any{"domain": "example.com"}},
		{"mx_toolbox.lookup_dmarc", "/api/v1/lookup/dmarc/example.com", map[string]any{"domain": "example.com"}},
		{"mx_toolbox.lookup_dns", "/api/v1/lookup/dns/example.com", map[string]any{"domain": "example.com"}},
		{"mx_toolbox.lookup_http", "/api/v1/lookup/http/example.com", map[string]any{"domain": "example.com"}},
		{"mx_toolbox.lookup_mta_sts_record", "/api/v1/lookup/mta-sts/example.com", map[string]any{"domain": "example.com"}},
		{"mx_toolbox.lookup_mx", "/api/v1/lookup/mx/example.com", map[string]any{"domain": "example.com"}},
		{"mx_toolbox.lookup_ping", "/api/v1/lookup/ping/example.com", map[string]any{"domain_or_ip": "example.com"}},
		{"mx_toolbox.lookup_smtp", "/api/v1/lookup/smtp/example.com", map[string]any{"domain": "example.com"}},
		{"mx_toolbox.lookup_spf", "/api/v1/lookup/spf/example.com", map[string]any{"domain": "example.com"}},
		{"mx_toolbox.usage_check", "/api/v1/Usage", map[string]any{}},
		{"mx_toolbox.monitor_status", "/api/v1/monitor", map[string]any{}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: mxToolboxTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != http.MethodGet || gotPath != tc.path || gotAuth != "mxt-secret" || out == nil {
				t.Errorf("got %s %s auth=%q out=%#v", gotMethod, gotPath, gotAuth, out)
			}
		})
	}
}

func TestMxToolboxErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newMxToolboxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"Message":"invalid mxt-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mx_toolbox.lookup_mx", Credentials: mxToolboxTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mx_toolbox.usage_check", Credentials: `not-json`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mx_toolbox.unknown", Credentials: mxToolboxTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mx_toolbox.usage_check", Credentials: mxToolboxTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "mxt-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
