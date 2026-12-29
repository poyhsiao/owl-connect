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

func TestLangbaseExecutor(t *testing.T) {
	t.Parallel()

	type recorded struct {
		method, path, authorization, body string
	}
	var last recorded
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		last = recorded{r.Method, r.URL.Path, r.Header.Get("Authorization"), string(raw)}
		w.Header().Set("content-type", "application/json")
		switch {
		case r.URL.Path == "/v1/memory" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `[{"name":"docs","description":"Docs"}]`)
		case r.URL.Path == "/v1/memory" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"name":"docs"}`)
		case r.URL.Path == "/v1/memory/docs" && r.Method == http.MethodDelete:
			_, _ = io.WriteString(w, `{"success":true}`)
		case r.URL.Path == "/v1/memory/retrieve":
			_, _ = io.WriteString(w, `[{"text":"answer","similarity":0.9,"meta":{"a":"b"}}]`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})
	executor := NewLangbaseExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	credentials := `{"apiKey":"lb-secret"}`

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "langbase.list_memories", Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list_memories: %v", err)
	}
	if last.method != http.MethodGet || last.path != "/v1/memory" || last.authorization != "Bearer lb-secret" {
		t.Fatalf("request = %#v", last)
	}
	if memories := out.(map[string]any)["memories"].([]any); len(memories) != 1 {
		t.Fatalf("memories = %#v", memories)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "langbase.create_memory", Credentials: credentials,
		Input: map[string]any{"name": "docs", "chunk_size": float64(500)},
	})
	if err != nil {
		t.Fatalf("create_memory: %v", err)
	}
	var created map[string]any
	_ = json.Unmarshal([]byte(last.body), &created)
	if created["name"] != "docs" || created["chunk_size"] != float64(500) {
		t.Fatalf("body = %s", last.body)
	}
	if out.(map[string]any)["memory"] == nil {
		t.Fatalf("out = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "langbase.delete_memory", Credentials: credentials,
		Input: map[string]any{"memoryName": "docs"},
	})
	if err != nil {
		t.Fatalf("delete_memory: %v", err)
	}
	if last.method != http.MethodDelete || last.path != "/v1/memory/docs" || out.(map[string]any)["success"] != true {
		t.Fatalf("delete = %#v, out = %#v", last, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "langbase.retrieve_memory", Credentials: credentials,
		Input: map[string]any{"query": "what?", "memory": "docs", "topK": float64(3)},
	})
	if err != nil {
		t.Fatalf("retrieve_memory: %v", err)
	}
	var retrieve map[string]any
	_ = json.Unmarshal([]byte(last.body), &retrieve)
	if retrieve["query"] != "what?" || retrieve["memory"] != "docs" {
		t.Fatalf("retrieve body = %s", last.body)
	}
	if matches := out.(map[string]any)["matches"].([]any); len(matches) != 1 {
		t.Fatalf("matches = %#v", matches)
	}

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"langbase.create_memory", nil},
		{"langbase.delete_memory", nil},
		{"langbase.retrieve_memory", nil},
		{"langbase.retrieve_memory", map[string]any{"query": "q"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "langbase.list_memories"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "langbase.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"bad lb-secret"}`)
	})
	executor.client, executor.baseURL = errorServer.Client(), errorServer.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "langbase.list_memories", Credentials: credentials,
	})
	if err == nil || strings.Contains(err.Error(), "lb-secret") {
		t.Fatalf("expected redacted error, got %v", err)
	}
}
