package comms

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
	"io"
)

func newGleapTestExecutor(t *testing.T, handler http.HandlerFunc) (*gleapExecutor, string) {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGleapExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	return executor, `{"apiKey":"test-key","projectId":"proj-1"}`
}

func TestGleapActions(t *testing.T) {
	t.Parallel()
	var gotAuth, gotProject, gotBody, gotPath string
	executor, credentials := newGleapTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotProject, gotPath = r.Header.Get("Authorization"), r.Header.Get("Project"), r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		_, _ = w.Write([]byte(`{"id":"t1","title":"Bug"}`))
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gleap.create_ticket", Input: map[string]any{"title": "Bug", "priority": "HIGH"}, Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("create_ticket: %v", err)
	}
	if gotAuth != "Bearer test-key" || gotProject != "proj-1" || gotPath != "/tickets" {
		t.Fatalf("auth=%q project=%q path=%q", gotAuth, gotProject, gotPath)
	}
	if gotBody != `{"priority":"HIGH","title":"Bug"}` {
		t.Fatalf("body = %s", gotBody)
	}
	if out.(map[string]any)["id"] != "t1" {
		t.Fatalf("out = %#v", out)
	}
}

func TestGleapValidationCredentialAndUpstreamError(t *testing.T) {
	t.Parallel()
	executor, credentials := newGleapTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad key test-key"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "gleap.create_ticket", Input: map[string]any{"title": "Bug"}, Credentials: credentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "test-key") {
		t.Fatalf("message = %q", err.Error())
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gleap.create_ticket", Input: map[string]any{"title": "Bug", "priority": "URGENT"}, Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gleap.create_contact", Input: map[string]any{"name": "Alice"}, Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	for _, creds := range []string{"", "not json", "{\"apiKey\":\" \"}", "{\"apiKey\":\"test-key\"}"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "gleap.create_ticket", Credentials: creds})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "gleap.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
