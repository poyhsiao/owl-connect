package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newGoodyTestExecutor(t *testing.T, handler http.HandlerFunc) (*goodyExecutor, string) {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGoodyExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	return executor, `{"apiKey":"test-key"}`
}

func TestGoodyActions(t *testing.T) {
	t.Parallel()
	var gotAuth, gotPath, gotQuery string
	executor, credentials := newGoodyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotPath, gotQuery = r.Header.Get("Authorization"), r.URL.EscapedPath(), r.URL.RawQuery
		_, _ = w.Write([]byte(`{"id":"p1","name":"Gift"}`))
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "goody.get_product", Input: map[string]any{"id": "a/b", "use_custom_catalog": true}, Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("get_product: %v", err)
	}
	if gotAuth != "Bearer test-key" || gotPath != "/v1/products/a%2Fb" || gotQuery != "use_custom_catalog=true" {
		t.Fatalf("auth=%q path=%q query=%q", gotAuth, gotPath, gotQuery)
	}
	if out.(map[string]any)["name"] != "Gift" {
		t.Fatalf("out = %#v", out)
	}
}

func TestGoodyValidationCredentialAndUpstreamError(t *testing.T) {
	t.Parallel()
	executor, credentials := newGoodyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad key test-key"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "goody.get_product", Input: map[string]any{"id": "p1"}, Credentials: credentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "test-key") {
		t.Fatalf("message = %q", err.Error())
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "goody.get_product", Input: map[string]any{"use_custom_catalog": "yes"}, Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	for _, creds := range []string{"", "not json", "{\"apiKey\":\" \"}"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "goody.get_product", Credentials: creds})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "goody.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
