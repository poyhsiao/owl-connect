package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const harpaAITestCredentials = `{"apiKey":"harpa_secret"}`

func newHarpaAITestExecutor(t *testing.T, handler http.HandlerFunc) *harpaAIExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewHarpaAIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestHarpaAIActions(t *testing.T) {
	t.Parallel()

	var bodies []map[string]any
	executor := newHarpaAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/grid" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer harpa_secret" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		bodies = append(bodies, body)
		_, _ = io.WriteString(w, `{"answer":"ok"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "harpa_ai.search_web", Credentials: harpaAITestCredentials,
		Input: map[string]any{"query": "owl connect"},
	})
	if err != nil {
		t.Fatalf("search_web: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "harpa_ai.run_ai_prompt", Credentials: harpaAITestCredentials,
		Input: map[string]any{"prompt": "summarize", "url": "https://example.com"},
	})
	if err != nil {
		t.Fatalf("run_ai_prompt: %v", err)
	}
	if len(bodies) != 2 || bodies[0]["action"] != "serp" || bodies[0]["query"] != "owl connect" ||
		bodies[1]["action"] != "prompt" || bodies[1]["prompt"] != "summarize" {
		t.Fatalf("bodies = %#v", bodies)
	}
}

func TestHarpaAIValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newHarpaAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"invalid harpa_secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "harpa_ai.scrape_web_page", Credentials: harpaAITestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "harpa_ai.search_web", Credentials: credentials,
			Input: map[string]any{"query": "test"},
		})
		providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "harpa_ai.search_web", Credentials: harpaAITestCredentials,
		Input: map[string]any{"query": "test"},
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || strings.Contains(runtimeError.Message, "harpa_secret") ||
		!strings.Contains(runtimeError.Message, "[REDACTED]") {
		t.Fatalf("error leaked secret: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "harpa_ai.unknown", Credentials: harpaAITestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
