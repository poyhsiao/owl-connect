package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newGoSquaredTestExecutor(t *testing.T, handler http.HandlerFunc) (*gosquaredExecutor, string) {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGoSquaredExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	return executor, `{"apiKey":"test-key","siteToken":"site-1"}`
}

func TestGoSquaredActions(t *testing.T) {
	t.Parallel()
	var gotQuery string
	executor, credentials := newGoSquaredTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		_, _ = w.Write([]byte(`{"visitors":3}`))
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gosquared.get_now_overview", Input: map[string]any{"from": "-1h"}, Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("get_now_overview: %v", err)
	}
	if !strings.Contains(gotQuery, "api_key=test-key") || !strings.Contains(gotQuery, "site_token=site-1") || !strings.Contains(gotQuery, "from=-1h") {
		t.Fatalf("query = %s", gotQuery)
	}
	if out.(map[string]any)["visitors"] != float64(3) {
		t.Fatalf("out = %#v", out)
	}
}

func TestGoSquaredValidationCredentialAndUpstreamError(t *testing.T) {
	t.Parallel()
	executor, credentials := newGoSquaredTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad key test-key"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "gosquared.get_now_overview", Input: map[string]any{"from": "-1h"}, Credentials: credentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "test-key") {
		t.Fatalf("message = %q", err.Error())
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gosquared.get_trends_aggregate", Input: map[string]any{"interval": "year"}, Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	for _, creds := range []string{"", "not json", "{\"apiKey\":\" \"}"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "gosquared.get_now_overview", Credentials: creds})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "gosquared.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
