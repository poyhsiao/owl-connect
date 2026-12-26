package ai

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const deutschlandgptTestCredentials = `{"apiKey":"dg-secret"}`

func newDeutschlandgptTestExecutor(t *testing.T, handler http.HandlerFunc) *deutschlandgptExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &deutschlandgptExecutor{client: server.Client(), baseURL: server.URL + "/v2"}
}

func TestDeutschlandgptActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		action   string
		input    map[string]any
		path     string
		method   string
		response string
		wantKey  string
	}{
		{
			name:     "list_models",
			action:   "deutschlandgpt.list_models",
			path:     "/v2/models",
			method:   http.MethodGet,
			response: `{"object":"list","data":[{"id":"gpt","object":"model"}]}`,
			wantKey:  "data",
		},
		{
			name:     "create_chat_completion",
			action:   "deutschlandgpt.create_chat_completion",
			input:    map[string]any{"model": "gpt", "messages": []any{map[string]any{"role": "user", "content": "hallo"}}},
			path:     "/v2/chat/completions",
			method:   http.MethodPost,
			response: `{"id":"c1","choices":[{"message":{"role":"assistant","content":"hallo"}}]}`,
			wantKey:  "choices",
		},
		{
			name:     "create_embeddings",
			action:   "deutschlandgpt.create_embeddings",
			input:    map[string]any{"input": "hallo"},
			path:     "/v2/embeddings",
			method:   http.MethodPost,
			response: `{"object":"list","data":[{"object":"embedding","index":0,"embedding":[0.1,0.2]}]}`,
			wantKey:  "data",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newDeutschlandgptTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != test.method || r.URL.Path != test.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, test.method, test.path)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer dg-secret" {
					t.Errorf("Authorization = %q", got)
				}
				_, _ = io.WriteString(w, test.response)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: deutschlandgptTestCredentials,
				Input:       test.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			if _, ok := out.(map[string]any)[test.wantKey]; !ok {
				t.Errorf("output = %#v, want key %q", out, test.wantKey)
			}
		})
	}
}

func TestDeutschlandgptValidation(t *testing.T) {
	t.Parallel()

	executor := newDeutschlandgptTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("unexpected upstream request")
	})
	tests := []struct {
		name   string
		action string
		input  map[string]any
		want   string
	}{
		{"stream true", "deutschlandgpt.create_chat_completion", map[string]any{"model": "m", "messages": []any{map[string]any{"role": "user", "content": "hi"}}, "stream": true}, "stream"},
		{"missing messages", "deutschlandgpt.create_chat_completion", map[string]any{"model": "m"}, "messages"},
		{"tool missing id", "deutschlandgpt.create_chat_completion", map[string]any{"model": "m", "messages": []any{map[string]any{"role": "tool", "content": "x"}}}, "tool_call_id"},
		{"empty embeddings input", "deutschlandgpt.create_embeddings", map[string]any{}, "input"},
		{"bad temperature", "deutschlandgpt.create_chat_completion", map[string]any{"model": "m", "messages": []any{map[string]any{"role": "user", "content": "hi"}}, "temperature": 3}, "temperature"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: deutschlandgptTestCredentials,
				Input:       test.input,
			})
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestDeutschlandgptCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newDeutschlandgptTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":{"message":"slow down dg-secret"}}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "deutschlandgpt.list_models",
		Credentials: deutschlandgptTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "dg-secret") {
		t.Errorf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "deutschlandgpt.list_models",
		Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
}
