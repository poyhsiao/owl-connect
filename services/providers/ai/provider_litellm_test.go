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

func litellmTestCredentials(baseURL string) string {
	return `{"apiKey":"llm-secret","baseUrl":"` + baseURL + `"}`
}

func newLitellmTestExecutor(t *testing.T, handler http.HandlerFunc) (*litellmExecutor, string) {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLitellmExecutor()
	executor.client = server.Client()
	executor.AllowPrivateNetwork = true
	return executor, server.URL
}

func TestLitellmActions(t *testing.T) {
	t.Parallel()

	executor, baseURL := newLitellmTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer llm-secret" {
			t.Errorf("authorization=%q", r.Header.Get("authorization"))
		}
		switch r.URL.Path {
		case "/v1/chat/completions":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["model"] != "gpt-4" {
				t.Errorf("body=%#v", body)
			}
			_, _ = io.WriteString(w, `{"id":"chat1","choices":[]}`)
		case "/v1/messages":
			_, _ = io.WriteString(w, `{"id":"msg1","content":[]}`)
		case "/v1/embeddings":
			_, _ = io.WriteString(w, `{"data":[{"embedding":[0.1]}]}`)
		case "/v1/models":
			_, _ = io.WriteString(w, `{"data":[{"id":"gpt-4"}]}`)
		case "/model/info":
			_, _ = io.WriteString(w, `{"data":[{"model_name":"gpt-4","model_info":{"id":"dep-1","litellm_provider":"openai"}}]}`)
		case "/key/info":
			_, _ = io.WriteString(w, `{"key":"llm-secret","info":{"spend":2,"max_budget":10,"models":["gpt-4"]}}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	})

	for _, action := range []string{
		"litellm.create_chat_completion", "litellm.create_message", "litellm.create_embedding",
		"litellm.list_models", "litellm.get_model_info", "litellm.get_key_info",
	} {
		input := map[string]any{}
		switch action {
		case "litellm.create_chat_completion":
			input["model"] = "gpt-4"
			input["messages"] = []any{map[string]any{"role": "user", "content": "hi"}}
		case "litellm.create_message":
			input["model"] = "gpt-4"
			input["max_tokens"] = float64(10)
			input["messages"] = []any{map[string]any{"role": "user", "content": "hi"}}
		case "litellm.create_embedding":
			input["model"] = "text-embedding-3-small"
			input["input"] = "hi"
		case "litellm.get_model_info":
			input["model"] = "gpt-4"
		}
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Input: input, Credentials: litellmTestCredentials(baseURL),
		})
		if err != nil {
			t.Errorf("%s: %v", action, err)
		}
		if action == "litellm.get_key_info" && out.(map[string]any)["remainingBudget"] != float64(8) {
			t.Errorf("key info=%#v", out)
		}
	}
}

func TestLitellmInputCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor, baseURL := newLitellmTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":{"message":"llm-secret leaked"}}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "litellm.create_chat_completion",
		Input:       map[string]any{"model": "gpt-4", "messages": []any{}, "stream": true},
		Credentials: litellmTestCredentials(baseURL),
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "litellm.list_models", Credentials: `{"apiKey":"llm-secret"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	blocked := NewLitellmExecutor()
	_, err = blocked.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "litellm.list_models", Credentials: `{"apiKey":"llm-secret","baseUrl":"http://127.0.0.1:1"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "litellm.list_models", Credentials: litellmTestCredentials(baseURL),
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "llm-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error not redacted: %v", err)
	}
}
