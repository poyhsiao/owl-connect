package ai

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const orcarouterCredentials = `{"apiKey":"orc-secret"}`

func newOrcarouterTestExecutor(t *testing.T, handler http.HandlerFunc) *orcarouterExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOrcarouterExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor
}

func TestOrcarouterActions(t *testing.T) {
	t.Parallel()

	var anthropicVersion string
	executor := newOrcarouterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer orc-secret" {
			t.Errorf("missing bearer auth")
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/models":
			_, _ = io.WriteString(w, `{"data":[{"id":"m1"}]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/chat/completions":
			_, _ = io.WriteString(w, `{"id":"chat-1","choices":[]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/messages":
			anthropicVersion = r.Header.Get("anthropic-version")
			_, _ = io.WriteString(w, `{"id":"msg-1","content":[]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/embeddings":
			_, _ = io.WriteString(w, `{"data":[{"embedding":[0.1]}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"message":"missing"}}`)
		}
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"orcarouter.list_models", map[string]any{}},
		{"orcarouter.create_chat_completion", map[string]any{"model": "m1", "messages": []any{}}},
		{"orcarouter.create_message", map[string]any{"model": "m1", "messages": []any{}}},
		{"orcarouter.create_embeddings", map[string]any{"model": "m1", "input": "hi"}},
	} {
		out, err := executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: orcarouterCredentials,
		})
		if err != nil || out == nil {
			t.Fatalf("%s: %v, out=%v", tc.action, err, out)
		}
	}
	if anthropicVersion != "2023-06-01" {
		t.Fatalf("anthropic-version = %q", anthropicVersion)
	}
}

func TestOrcarouterValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOrcarouterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"orc-secret rejected"}}`)
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"orcarouter.create_chat_completion", map[string]any{"stream": true}},
		{"orcarouter.create_message", map[string]any{"stream": true}},
	} {
		_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: orcarouterCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	for _, bad := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: "orcarouter.list_models", Credentials: bad,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}

	_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "orcarouter.list_models", Credentials: orcarouterCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "orc-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "orcarouter.unknown", Credentials: orcarouterCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newOrcarouterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":{"message":"slow down"}}`)
	})
	_, err = limited.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "orcarouter.list_models", Credentials: orcarouterCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
