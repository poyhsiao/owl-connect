package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const togetherAITestCredentials = `{"apiKey":"together-secret"}`

func newTogetherAITestExecutor(t *testing.T, handler http.HandlerFunc) *togetherAIExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTogetherAIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTogetherAIActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		method   string
		wantPath string
	}{
		{action: "together_ai.list_models", method: http.MethodGet, wantPath: "/models"},
		{action: "together_ai.create_chat_completion", input: map[string]any{"model": "meta-llama/Llama-3", "messages": []any{map[string]any{"role": "user", "content": "hi"}}}, method: http.MethodPost, wantPath: "/chat/completions"},
		{action: "together_ai.create_embedding", input: map[string]any{"model": "BAAI/bge-large-en-v1.5", "input": "hi"}, method: http.MethodPost, wantPath: "/embeddings"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTogetherAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer together-secret" {
					t.Errorf("authorization = %q", got)
				}
				if tc.method == http.MethodPost {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("body decode: %v", err)
					}
					if len(body) == 0 {
						t.Error("empty JSON body")
					}
				}
				_, _ = w.Write([]byte(`{"data":[]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: togetherAITestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestTogetherAIValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTogetherAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"together-secret rejected"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "together_ai.list_models", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "together_ai.create_chat_completion", Credentials: togetherAITestCredentials,
		Input: map[string]any{"stream": true},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "together_ai.list_models", Credentials: togetherAITestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "together-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "together_ai.unknown", Credentials: togetherAITestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
