package ai

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newGlyphicTestExecutor(t *testing.T, handler http.HandlerFunc) (*glyphicExecutor, string) {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGlyphicExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	return executor, `{"apiKey":"test-key"}`
}

func TestGlyphicActions(t *testing.T) {
	t.Parallel()
	var gotKey, gotPath, gotQuery string
	executor, credentials := newGlyphicTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotPath, gotQuery = r.Header.Get("X-API-Key"), r.URL.EscapedPath(), r.URL.RawQuery
		_, _ = w.Write([]byte(`{"id":"c1","title":"Demo"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "glyphic.get_call", Input: map[string]any{"callId": "a/b"}, Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("get_call: %v", err)
	}
	if gotKey != "test-key" || gotPath != "/v1/calls/a%2Fb" {
		t.Fatalf("key=%q path=%q", gotKey, gotPath)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "glyphic.list_calls", Input: map[string]any{"direction": "next", "tagIds": []any{"t1", "t2"}}, Credentials: credentials,
	})
	if err != nil || gotPath != "/v1/calls/" || gotQuery != "direction=next&tag_ids=t1%2Ct2" {
		t.Fatalf("list_calls: path=%q query=%q err=%v", gotPath, gotQuery, err)
	}
}

func TestGlyphicValidationCredentialAndUpstreamError(t *testing.T) {
	t.Parallel()
	executor, credentials := newGlyphicTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad key test-key"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "glyphic.get_call", Input: map[string]any{"callId": "c1"}, Credentials: credentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "test-key") {
		t.Fatalf("message = %q", err.Error())
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "glyphic.list_calls", Input: map[string]any{"direction": "sideways"}, Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	for _, creds := range []string{"", "not json", "{\"apiKey\":\" \"}"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "glyphic.get_call", Credentials: creds})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "glyphic.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
