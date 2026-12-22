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

func TestJinaAIExecutor(t *testing.T) {
	t.Parallel()

	var authorization string
	var body map[string]any
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case "/v1/embeddings":
			_, _ = io.WriteString(w, `{"data":[{"embedding":[0.1,0.2]}]}`)
		case "/v1/rerank":
			_, _ = io.WriteString(w, `{"results":[{"index":0,"relevance_score":0.9}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"detail":"missing"}`)
		}
	})

	executor := NewJinaAIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "jina_ai.create_embeddings",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"model": "jina-embeddings-v3", "input": []any{"hello"}},
	})
	if err != nil {
		t.Fatalf("create_embeddings: %v", err)
	}
	if authorization != "Bearer secret" {
		t.Fatalf("authorization = %q", authorization)
	}
	if body["model"] != "jina-embeddings-v3" {
		t.Fatalf("body = %#v", body)
	}
	if _, ok := out.(map[string]any)["data"]; !ok {
		t.Fatalf("out = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "jina_ai.rerank_documents",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"model": "jina-reranker-v2", "query": "q", "documents": []any{"a"}},
	})
	if err != nil {
		t.Fatalf("rerank_documents: %v", err)
	}
	if _, ok := out.(map[string]any)["results"]; !ok {
		t.Fatalf("out = %#v", out)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jina_ai.create_embeddings",
		Input:    map[string]any{"model": "m", "input": []any{"x"}},
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "jina_ai.create_embeddings",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"input": []any{"x"}},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "jina_ai.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"detail":"slow down"}`)
	})
	executor.client, executor.baseURL = errorServer.Client(), errorServer.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "jina_ai.rerank_documents",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"model": "m", "query": "q", "documents": []any{"a"}},
	})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	invalidServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "not json")
	})
	executor.client, executor.baseURL = invalidServer.Client(), invalidServer.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "jina_ai.create_embeddings",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"model": "m", "input": []any{"x"}},
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
