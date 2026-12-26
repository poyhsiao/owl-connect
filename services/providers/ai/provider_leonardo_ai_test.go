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

const leonardoAITestCredentials = `{"apiKey":"leonardo-secret"}`

func newLeonardoAITestExecutor(t *testing.T, handler http.HandlerFunc) *leonardoAIExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLeonardoAIExecutor()
	executor.client, executor.baseURL, executor.v1BaseURL = server.Client(), server.URL, server.URL
	return executor
}

func TestLeonardoAIActions(t *testing.T) {
	t.Parallel()

	executor := newLeonardoAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer leonardo-secret" {
			t.Errorf("authorization=%q", r.Header.Get("authorization"))
		}
		switch r.URL.Path {
		case "/models":
			_, _ = io.WriteString(w, `{"productionApiAvailableModels":[{"id":"m1","name":"Phoenix"}]}`)
		case "/generations":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["model"] != "m1" {
				t.Errorf("body=%#v", body)
			}
			_, _ = io.WriteString(w, `{"sdGenerationJob":{"generationId":"g1"},"apiCreditCost":5}`)
		case "/generations/g1":
			_, _ = io.WriteString(w, `{"generations_by_pk":{"id":"g1","status":"COMPLETE","images":[{"id":"i1","url":"https://example.com/i1.png"}]}}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "leonardo_ai.list_models", Credentials: leonardoAITestCredentials,
	})
	if err != nil {
		t.Fatalf("list_models: %v", err)
	}
	if out.(map[string]any)["models"].([]any)[0].(map[string]any)["id"] != "m1" {
		t.Fatalf("models=%#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "leonardo_ai.create_generation",
		Input:       map[string]any{"model": "m1", "parameters": map[string]any{"prompt": "cat"}},
		Credentials: leonardoAITestCredentials,
	})
	if err != nil || out.(map[string]any)["generationId"] != "g1" {
		t.Fatalf("create_generation: %#v, %v", out, err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "leonardo_ai.get_generation", Input: map[string]any{"generationId": "g1"},
		Credentials: leonardoAITestCredentials,
	})
	if err != nil || out.(map[string]any)["status"] != "COMPLETE" || len(out.(map[string]any)["images"].([]any)) != 1 {
		t.Fatalf("get_generation: %#v, %v", out, err)
	}
}

func TestLeonardoAIInputCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newLeonardoAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":"leo leonardo-secret"}`)
	})

	for _, req := range []contract.ExecuteRequest{
		{ActionID: "leonardo_ai.create_generation", Input: map[string]any{"model": "m1"}, Credentials: leonardoAITestCredentials},
		{ActionID: "leonardo_ai.create_generation", Input: map[string]any{"parameters": map[string]any{}}, Credentials: leonardoAITestCredentials},
		{ActionID: "leonardo_ai.get_generation", Credentials: leonardoAITestCredentials},
	} {
		_, err := executor.Execute(context.Background(), req)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "leonardo_ai.list_models", Credentials: `{}`,
	})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "leonardo_ai.list_models", Credentials: leonardoAITestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "leonardo-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error not redacted: %v", err)
	}
}
