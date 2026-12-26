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

func newGodialTestExecutor(t *testing.T, handler http.HandlerFunc) (*godialExecutor, string) {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGoDialExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	return executor, `{"apiKey":"test-key"}`
}

func TestGoDialActions(t *testing.T) {
	t.Parallel()
	var gotQuery, gotBody, gotContentType string
	executor, credentials := newGodialTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery, gotContentType = r.URL.RawQuery, r.Header.Get("Content-Type")
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		_, _ = w.Write([]byte(`{"success":true}`))
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "godial.create_contact",
		Input:       map[string]any{"phone": "123", "listId": "1", "name": "Alice", "customFields": map[string]any{"k": "v"}},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("create_contact: %v", err)
	}
	if gotQuery != "access_token=test-key" {
		t.Fatalf("query = %s", gotQuery)
	}
	if !strings.HasPrefix(gotContentType, "application/x-www-form-urlencoded") || !strings.Contains(gotBody, "phone=123") || !strings.Contains(gotBody, "listId=1") {
		t.Fatalf("content-type=%q body=%q", gotContentType, gotBody)
	}
	if out.(map[string]any)["success"] != true {
		t.Fatalf("out = %#v", out)
	}
}

func TestGoDialValidationCredentialAndUpstreamError(t *testing.T) {
	t.Parallel()
	executor, credentials := newGodialTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad key test-key"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "godial.create_contact", Input: map[string]any{"phone": "123", "listId": "1"}, Credentials: credentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "test-key") {
		t.Fatalf("message = %q", err.Error())
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "godial.create_contact", Input: map[string]any{"listId": "1"}, Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "godial.create_contact", Input: map[string]any{"phone": "123", "listId": "1", "assignmentMode": "bad"}, Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	for _, creds := range []string{"", "not json", "{\"apiKey\":\" \"}"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "godial.create_contact", Credentials: creds})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "godial.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
