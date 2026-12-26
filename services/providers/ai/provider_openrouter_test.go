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

const openrouterCredentials = `{"apiKey":"or-key-secret"}`

func newOpenrouterTestExecutor(t *testing.T, handler http.HandlerFunc) *openrouterExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOpenrouterExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor
}

func TestOpenrouterActions(t *testing.T) {
	t.Parallel()

	var chatBody map[string]any
	var headers http.Header
	executor := newOpenrouterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer or-key-secret" {
			t.Errorf("missing bearer auth")
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/chat/completions":
			headers = r.Header.Clone()
			_ = json.NewDecoder(r.Body).Decode(&chatBody)
			_, _ = io.WriteString(w, `{"id":"gen-1","choices":[]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/credits/coinbase":
			_, _ = io.WriteString(w, `{"url":"https://coinbase.com/charge"}`)
		case r.Method == http.MethodPost && r.URL.Path == "/messages":
			_, _ = io.WriteString(w, `{"id":"msg-1","content":[]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/credits":
			_, _ = io.WriteString(w, `{"data":{"total_credits":10}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/key":
			_, _ = io.WriteString(w, `{"data":{"label":"my key"}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/generation":
			if r.URL.Query().Get("id") != "gen-1" {
				t.Errorf("id = %q", r.URL.Query().Get("id"))
			}
			_, _ = io.WriteString(w, `{"data":{"id":"gen-1"}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/models/count":
			if r.URL.Query().Get("output_modalities") != "text" {
				t.Errorf("query = %q", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `{"data":{"count":5}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/models":
			w.Header().Set("Content-Type", "application/xml")
			_, _ = io.WriteString(w, `<rss></rss>`)
		case r.Method == http.MethodGet && r.URL.Path == "/embeddings/models":
			_, _ = io.WriteString(w, `{"data":[]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/models/openai/gpt-4o/endpoints":
			_, _ = io.WriteString(w, `{"data":[]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/providers":
			_, _ = io.WriteString(w, `{"data":[]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/models/user":
			_, _ = io.WriteString(w, `{"data":[]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/endpoints/zdr":
			_, _ = io.WriteString(w, `{"data":[]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"message":"missing"}}`)
		}
	})

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"openrouter.create_chat_completion", map[string]any{"model": "openai/gpt-4o", "messages": []any{map[string]any{"role": "user", "content": "hi"}}, "functions": []any{map[string]any{"name": "fn"}}, "httpReferer": "https://example.com", "xTitle": "My App"}},
		{"openrouter.create_coinbase_charge", map[string]any{"amount": 10, "httpReferer": "https://example.com"}},
		{"openrouter.create_message", map[string]any{"model": "anthropic/claude", "messages": []any{}, "xTitle": "My App"}},
		{"openrouter.get_credits", map[string]any{}},
		{"openrouter.get_current_key", map[string]any{}},
		{"openrouter.get_generation", map[string]any{"id": "gen-1"}},
		{"openrouter.get_models_count", map[string]any{"outputModalities": "text"}},
		{"openrouter.list_available_models", map[string]any{"useRss": true}},
		{"openrouter.list_embedding_models", map[string]any{}},
		{"openrouter.list_model_endpoints", map[string]any{"author": "openai", "slug": "gpt-4o"}},
		{"openrouter.list_providers", map[string]any{}},
		{"openrouter.list_user_models", map[string]any{}},
		{"openrouter.list_zdr_endpoints", map[string]any{}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			out, err := executor.Execute(t.Context(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: openrouterCredentials,
			})
			if err != nil || out == nil {
				t.Fatalf("Execute: %v, out=%v", err, out)
			}
		})
	}
	if headers.Get("HTTP-Referer") != "https://example.com" || headers.Get("X-Title") != "My App" {
		t.Fatalf("custom headers = %v", headers)
	}
	tools, ok := chatBody["tools"].([]any)
	if !ok || len(tools) != 1 || tools[0].(map[string]any)["type"] != "function" {
		t.Fatalf("chat tools = %v", chatBody)
	}
	if _, exists := chatBody["httpReferer"]; exists {
		t.Fatalf("header input leaked into body: %v", chatBody)
	}
}

func TestOpenrouterValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOpenrouterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"or-key-secret rejected"}}`)
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"openrouter.create_chat_completion", map[string]any{"model": "x", "stream": true}},
		{"openrouter.create_message", map[string]any{"model": "x", "stream": true}},
		{"openrouter.get_generation", map[string]any{}},
		{"openrouter.list_model_endpoints", map[string]any{"author": "openai"}},
	} {
		_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: openrouterCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	for _, bad := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: "openrouter.get_credits", Credentials: bad,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}

	_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "openrouter.get_credits", Credentials: openrouterCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "or-key-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "openrouter.unknown", Credentials: openrouterCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newOpenrouterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":{"message":"slow down"}}`)
	})
	_, err = limited.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "openrouter.get_credits", Credentials: openrouterCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
