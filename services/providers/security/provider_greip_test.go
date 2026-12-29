package security

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newGreipTestExecutor(t *testing.T, handler http.HandlerFunc) (*greipExecutor, string) {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGreipExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	return executor, `{"apiKey":"test-key"}`
}

func TestGreipActions(t *testing.T) {
	t.Parallel()
	var gotAuth, gotQuery string
	executor, credentials := newGreipTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotQuery = r.Header.Get("Authorization"), r.URL.RawQuery
		_, _ = w.Write([]byte(`{"status":"success","data":{"country":"TW"}}`))
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "greip.lookup_ip", Input: map[string]any{"ip": "1.1.1.1"}, Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("lookup_ip: %v", err)
	}
	if gotAuth != "Bearer test-key" || gotQuery != "format=JSON&ip=1.1.1.1" {
		t.Fatalf("auth=%q query=%q", gotAuth, gotQuery)
	}
	if out.(map[string]any)["status"] != "success" {
		t.Fatalf("out = %#v", out)
	}
}

func TestGreipValidationCredentialAndUpstreamError(t *testing.T) {
	t.Parallel()
	executor, credentials := newGreipTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"description":"bad key test-key"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "greip.lookup_ip", Input: map[string]any{"ip": "1.1.1.1"}, Credentials: credentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "test-key") {
		t.Fatalf("message = %q", err.Error())
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "greip.lookup_ip", Input: map[string]any{"ip": "not-an-ip"}, Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "greip.lookup_country", Input: map[string]any{"CountryCode": "tw", "mode": "bad"}, Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	for _, creds := range []string{"", "not json", "{\"apiKey\":\" \"}"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "greip.lookup_ip", Credentials: creds})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "greip.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
