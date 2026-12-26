package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newGrafanaCloudTestExecutor(t *testing.T, handler http.HandlerFunc) (*grafana_cloudExecutor, string) {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGrafanaCloudExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	return executor, `{"apiKey":"test-key","orgSlug":"my-org"}`
}

func TestGrafanaCloudActions(t *testing.T) {
	t.Parallel()
	var gotAuth, gotPath, gotQuery string
	executor, credentials := newGrafanaCloudTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotPath, gotQuery = r.Header.Get("Authorization"), r.URL.Path, r.URL.RawQuery
		_, _ = w.Write([]byte(`{"items":[{"slug":"stack-1"}]}`))
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "grafana_cloud.list_stacks", Input: map[string]any{"pageSize": float64(10)}, Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list_stacks: %v", err)
	}
	if gotAuth != "Bearer test-key" || gotPath != "/orgs/my-org/instances" || gotQuery != "pageSize=10" {
		t.Fatalf("auth=%q path=%q query=%q", gotAuth, gotPath, gotQuery)
	}
	if out.(map[string]any)["items"].([]any)[0].(map[string]any)["slug"] != "stack-1" {
		t.Fatalf("out = %#v", out)
	}
}

func TestGrafanaCloudValidationCredentialAndUpstreamError(t *testing.T) {
	t.Parallel()
	executor, credentials := newGrafanaCloudTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad key test-key"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "grafana_cloud.list_stacks", Input: map[string]any{"pageSize": float64(10)}, Credentials: credentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "test-key") {
		t.Fatalf("message = %q", err.Error())
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "grafana_cloud.get_stack_connectivity", Input: map[string]any{"stackSlug": " "}, Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	for _, creds := range []string{"", "not json", "{\"apiKey\":\" \"}", "{\"apiKey\":\"test-key\"}"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "grafana_cloud.list_stacks", Credentials: creds})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "grafana_cloud.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
