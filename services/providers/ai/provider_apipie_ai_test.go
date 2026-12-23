package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const apipieAiTestCredentials = `{"apiKey":"pp_test"}`

func apipieAiTestExecutor(t *testing.T, handler http.HandlerFunc) *apipieAiExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewApipieAiExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/v1"

	return executor
}

func TestApipieAiActions(t *testing.T) {
	t.Parallel()

	var method, path, authorization string
	var body map[string]any
	executor := apipieAiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, authorization = r.Method, r.URL.Path, r.Header.Get("Authorization")
		body = nil
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		switch r.URL.Path {
		case "/v1/models":
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"gpt-4o","type":"llm"}]}`)
		case "/v1/models/details":
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"gpt-4o","context_length":128000}]}`)
		case "/v1/chat/completions":
			_, _ = io.WriteString(w, `{"id":"chat-1","choices":[{"index":0,"message":{"role":"assistant","content":"hi"}}]}`)
		case "/v1/embeddings":
			_, _ = io.WriteString(w, `{"object":"list","data":[{"object":"embedding","index":0,"embedding":[0.1]}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"message":"missing"}}`)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "apipie_ai.list_models",
		Credentials: apipieAiTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_models: %v", err)
	}
	if method != http.MethodGet || path != "/v1/models" || authorization != "Bearer pp_test" {
		t.Fatalf("request = %s %s %q", method, path, authorization)
	}
	if models := out.(map[string]any)["data"].([]any); len(models) != 1 {
		t.Fatalf("models = %#v", models)
	}

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "apipie_ai.list_detailed_models",
		Credentials: apipieAiTestCredentials,
	}); err != nil {
		t.Fatalf("list_detailed_models: %v", err)
	}
	if path != "/v1/models/details" {
		t.Fatalf("detailed path = %s", path)
	}

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "apipie_ai.create_chat_completion",
		Credentials: apipieAiTestCredentials,
		Input: map[string]any{
			"model":    "gpt-4o",
			"messages": []any{map[string]any{"role": "user", "content": "hello"}},
			"stream":   false,
		},
	}); err != nil {
		t.Fatalf("create_chat_completion: %v", err)
	}
	if method != http.MethodPost || path != "/v1/chat/completions" {
		t.Fatalf("chat request = %s %s", method, path)
	}
	if body["model"] != "gpt-4o" || body["stream"] != false {
		t.Fatalf("chat body = %#v", body)
	}

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "apipie_ai.create_embedding",
		Credentials: apipieAiTestCredentials,
		Input:       map[string]any{"model": "text-embedding-3-small", "input": "hello"},
	}); err != nil {
		t.Fatalf("create_embedding: %v", err)
	}
	if method != http.MethodPost || path != "/v1/embeddings" || body["input"] != "hello" {
		t.Fatalf("embedding request = %s %s %#v", method, path, body)
	}
}

func TestApipieAiInvalidInput(t *testing.T) {
	t.Parallel()

	executor := apipieAiTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("invalid input must not reach the upstream")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "apipie_ai.create_chat_completion",
		Credentials: apipieAiTestCredentials,
		Input:       map[string]any{"model": "gpt-4o", "messages": []any{}, "stream": true},
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "apipie_ai.unknown",
		Credentials: apipieAiTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestApipieAiUpstreamErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		status     int
		body       string
		wantCode   string
		wantStatus int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"error":{"message":"slow down"}}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"error":{"message":"bad key"}}`, "provider_error", http.StatusBadGateway},
		{"forbidden", http.StatusForbidden, `{"error":{"message":"forbidden"}}`, "provider_error", http.StatusBadGateway},
		{"bad request", http.StatusBadRequest, `{"error":{"message":"bad model"}}`, "invalid_input", http.StatusUnprocessableEntity},
		{"unprocessable", http.StatusUnprocessableEntity, `{"error":{"message":"bad input"}}`, "invalid_input", http.StatusUnprocessableEntity},
		{"server error", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := apipieAiTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "apipie_ai.list_models",
				Credentials: apipieAiTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.wantCode, test.wantStatus)
		})
	}
}

func TestApipieAiCredentialAndIdentity(t *testing.T) {
	t.Parallel()

	executor := apipieAiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer pp_test" {
			t.Errorf("Authorization = %q", got)
		}
		_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"gpt-4o"}]}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "apipie_ai.list_models"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	if _, err := executor.QueryIdentity(context.Background(), apipieAiTestCredentials); err != nil {
		t.Fatalf("identity: %v", err)
	}

	rejected := apipieAiTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"bad key"}}`)
	})
	_, err = rejected.QueryIdentity(context.Background(), apipieAiTestCredentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	limited := apipieAiTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":{"message":"slow down"}}`)
	})
	_, err = limited.QueryIdentity(context.Background(), apipieAiTestCredentials)
	providertest.AssertRuntimeCode(t, err, "rate_limited")
}
