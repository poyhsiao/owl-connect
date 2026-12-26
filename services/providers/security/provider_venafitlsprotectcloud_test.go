package security

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const venafiTestCredentials = `{"apiKey":"venafi-secret","region":"us"}`

func newVenafiTestExecutor(t *testing.T, handler http.HandlerFunc) *venafitlsprotectcloudExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewVenafitlsprotectcloudExecutor()
	executor.usURL, executor.euURL = server.URL, server.URL
	return executor
}

func TestVenafitlsprotectcloudActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, path, wantKey, response string
		input                           map[string]any
	}{
		{action: "venafitlsprotectcloud.get_certificate", path: "/outagedetection/v1/certificates/c1", wantKey: "certificate", response: `{"id":"c1"}`,
			input: map[string]any{"certificateId": "c1"}},
		{action: "venafitlsprotectcloud.list_certificates", path: "/outagedetection/v1/certificates", wantKey: "certificates", response: `{"certificates":[{"id":"c1"}],"total":1}`,
			input: map[string]any{"limit": 10}},
		{action: "venafitlsprotectcloud.get_certificate_request", path: "/outagedetection/v1/certificaterequests/r1", wantKey: "certificateRequest", response: `{"id":"r1"}`,
			input: map[string]any{"certificateRequestId": "r1"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newVenafiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.path {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.path)
				}
				if got := r.Header.Get("tppl-api-key"); got != "venafi-secret" {
					t.Errorf("tppl-api-key = %q", got)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: venafiTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := result[tc.wantKey]; !ok {
				t.Fatalf("missing %q in %#v", tc.wantKey, result)
			}
		})
	}
}

func TestVenafitlsprotectcloudValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newVenafiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"invalid venafi-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "venafitlsprotectcloud.list_certificates", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "venafitlsprotectcloud.list_certificates", Credentials: `{"apiKey":"venafi-secret","region":"ap"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "venafitlsprotectcloud.get_certificate", Credentials: venafiTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "venafitlsprotectcloud.unknown", Credentials: venafiTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "venafitlsprotectcloud.list_certificates", Credentials: venafiTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "venafi-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newVenafiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "venafitlsprotectcloud.list_certificates", Credentials: venafiTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
