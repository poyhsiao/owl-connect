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

const cohereTestCredentials = `{"apiKey":"co_secret"}`

func newCohereTestExecutor(t *testing.T, handler http.HandlerFunc) *CohereExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCohereExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCohereActions(t *testing.T) {
	t.Parallel()

	var paths []string
	var gotAuth string
	var bodies []map[string]any
	executor := newCohereTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.Path)
		gotAuth = r.Header.Get("Authorization")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		bodies = append(bodies, body)
		_, _ = io.WriteString(w, `{"id":"resp_1","texts":["ok"],"embeddings":[[0.1]],"results":[]}`)
	})

	cases := []struct {
		actionID string
		input    map[string]any
		want     string
	}{
		{"cohere.chat", map[string]any{"model": "command-a-03-2025", "messages": []any{map[string]any{"role": "user", "content": "hi"}}}, "POST /v2/chat"},
		{"cohere.embed_texts", map[string]any{"model": "embed-v4.0", "texts": []any{"hello"}}, "POST /v2/embed"},
		{"cohere.rerank_documents", map[string]any{"model": "rerank-v3.5", "query": "hi", "documents": []any{"a"}}, "POST /v2/rerank"},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.actionID, Input: tc.input, Credentials: cohereTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.actionID, err)
		}
		if out.(map[string]any)["id"] != "resp_1" {
			t.Fatalf("%s output = %#v", tc.actionID, out)
		}
	}
	if len(paths) != 3 || paths[0] != "POST /v2/chat" || paths[1] != "POST /v2/embed" || paths[2] != "POST /v2/rerank" {
		t.Fatalf("paths = %#v", paths)
	}
	if gotAuth != "Bearer co_secret" || bodies[1]["model"] != "embed-v4.0" {
		t.Fatalf("auth = %q, bodies = %#v", gotAuth, bodies)
	}
}

func TestCohereErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newCohereTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/chat" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"message":"bad co_secret"}`)
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"slow down"}`)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "cohere.chat", Input: map[string]any{"model": "m", "messages": []any{}}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "cohere.chat", Input: map[string]any{"stream": true}, Credentials: cohereTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "cohere.embed_texts", Input: map[string]any{"images": []any{"a"}}, Credentials: cohereTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "cohere.chat", Input: map[string]any{"model": "m"}, Credentials: cohereTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "co_secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "cohere.rerank_documents", Input: map[string]any{}, Credentials: cohereTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
