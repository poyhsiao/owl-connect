package ai

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
	"io"
)

func newGriptapeTestExecutor(t *testing.T, handler http.HandlerFunc) (*griptapeExecutor, string) {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGriptapeExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	return executor, `{"apiKey":"test-key"}`
}

func TestGriptapeActions(t *testing.T) {
	t.Parallel()
	var gotAuth, gotBody, gotPath string
	executor, credentials := newGriptapeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotPath = r.Header.Get("Authorization"), r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		_, _ = w.Write([]byte(`{"id":"ast-1","name":"Helper"}`))
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "griptape.create_assistant", Input: map[string]any{"name": "Helper"}, Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("create_assistant: %v", err)
	}
	if gotAuth != "Bearer test-key" || gotPath != "/assistants" || gotBody != `{"name":"Helper"}` {
		t.Fatalf("auth=%q path=%q body=%s", gotAuth, gotPath, gotBody)
	}
	if out.(map[string]any)["id"] != "ast-1" {
		t.Fatalf("out = %#v", out)
	}
}

func TestGriptapeValidationCredentialAndUpstreamError(t *testing.T) {
	t.Parallel()
	executor, credentials := newGriptapeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad key test-key"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "griptape.create_assistant", Input: map[string]any{"name": "Helper"}, Credentials: credentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "test-key") {
		t.Fatalf("message = %q", err.Error())
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "griptape.create_assistant", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	for _, creds := range []string{"", "not json", "{\"apiKey\":\" \"}"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "griptape.create_assistant", Credentials: creds})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "griptape.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
