package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const deepseekTestCredentials = `{"apiKey":"ds-secret"}`

func newDeepseekTestExecutor(t *testing.T, handler http.HandlerFunc) *deepseekExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewDeepseekExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestDeepseekActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path, authHeader, wantAuth string
		input                                      map[string]any
		wantBody                                   bool
	}{
		{"deepseek.search", http.MethodPost, "/v1/tools/search", "Authorization", "Bearer ds-secret", map[string]any{"query": "Go"}, true},
		{"deepseek.fetch", http.MethodPost, "/v1/tools/fetch", "Authorization", "Bearer ds-secret", map[string]any{"url": "https://example.com"}, true},
		{"deepseek.list_models", http.MethodGet, "/models", "Authorization", "Bearer ds-secret", nil, false},
		{"deepseek.get_user_balance", http.MethodGet, "/user/balance", "Authorization", "Bearer ds-secret", nil, false},
		{"deepseek.create_chat_completion", http.MethodPost, "/chat/completions", "Authorization", "Bearer ds-secret", map[string]any{"model": "deepseek-chat", "messages": []any{map[string]any{"role": "user", "content": "hi"}}}, true},
		{"deepseek.create_anthropic_message", http.MethodPost, "/anthropic/v1/messages", "x-api-key", "ds-secret", map[string]any{"model": "claude", "max_tokens": float64(10), "messages": []any{map[string]any{"role": "user", "content": "hi"}}}, true},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotAuth string
			var gotBody map[string]any
			executor := newDeepseekTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotAuth = r.Method, r.URL.Path, r.Header.Get(tc.authHeader)
				_ = json.NewDecoder(r.Body).Decode(&gotBody)
				_, _ = io.WriteString(w, `{"ok":true}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: deepseekTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotAuth != tc.wantAuth {
				t.Errorf("request = %s %s auth=%q", gotMethod, gotPath, gotAuth)
			}
			if tc.wantBody && len(gotBody) == 0 {
				t.Error("expected JSON body")
			}
			if out.(map[string]any)["ok"] != true {
				t.Errorf("payload = %#v", out)
			}
		})
	}
}

func TestDeepseekValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newDeepseekTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":{"message":"invalid ds-secret"}}`)
	})

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"deepseek.fetch", map[string]any{"url": "ftp://example.com"}},
		{"deepseek.fetch", map[string]any{"url": "https://user:pass@example.com"}},
		{"deepseek.create_chat_completion", map[string]any{"model": "deepseek-chat", "messages": []any{map[string]any{"role": "user", "content": "hi"}}, "stream": true}},
		{"deepseek.create_anthropic_message", map[string]any{"model": "claude", "max_tokens": float64(10), "messages": []any{map[string]any{"role": "user", "content": "hi"}}, "stream": true}},
		{"deepseek.search", map[string]any{}},
	}
	for _, tc := range cases {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: deepseekTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "deepseek.list_models", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "deepseek.unknown", Credentials: deepseekTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "deepseek.list_models", Credentials: deepseekTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "ds-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}

func TestDeepseekRateLimited(t *testing.T) {
	t.Parallel()

	executor := newDeepseekTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, "rate limit exceeded")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "deepseek.create_chat_completion", Input: map[string]any{"model": "deepseek-chat", "messages": []any{map[string]any{"role": "user", "content": "hi"}}},
		Credentials: deepseekTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
