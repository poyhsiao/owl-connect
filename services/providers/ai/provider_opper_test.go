package ai

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const opperCredentials = `{"apiKey":"opper-secret"}`

func newOpperTestExecutor(t *testing.T, handler http.HandlerFunc) *opperExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOpperExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor
}

func TestOpperActions(t *testing.T) {
	t.Parallel()

	var anthropicVersion string
	var messageBody map[string]any
	executor := newOpperTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer opper-secret" {
			t.Errorf("missing bearer auth")
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/models":
			_, _ = io.WriteString(w, `{"data":[{"id":"model-1"}]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/chat/completions":
			_, _ = io.WriteString(w, `{"id":"chat-1","choices":[]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/messages":
			anthropicVersion = r.Header.Get("anthropic-version")
			_ = json.NewDecoder(r.Body).Decode(&messageBody)
			_, _ = io.WriteString(w, `{"id":"msg-1","content":[]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"opper.list_models", map[string]any{}},
		{"opper.create_chat_completion", map[string]any{"model": "model-1", "messages": []any{}}},
		{"opper.create_message", map[string]any{"model": "model-1", "messages": []any{}, "max_tokens": 10}},
	} {
		out, err := executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: opperCredentials,
		})
		if err != nil || out == nil {
			t.Fatalf("%s: %v, out=%v", tc.action, err, out)
		}
	}
	if anthropicVersion != "2023-06-01" || messageBody["max_tokens"] != float64(10) {
		t.Fatalf("create_message headers/body = %q / %v", anthropicVersion, messageBody)
	}
}

func TestOpperValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOpperTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"opper-secret rejected"}}`)
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"opper.create_chat_completion", map[string]any{"stream": true}},
		{"opper.create_message", map[string]any{"stream": true}},
	} {
		_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: opperCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	for _, bad := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: "opper.list_models", Credentials: bad,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}

	_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "opper.list_models", Credentials: opperCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "opper-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "opper.unknown", Credentials: opperCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newOpperTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":{"message":"slow down"}}`)
	})
	_, err = limited.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "opper.list_models", Credentials: opperCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
