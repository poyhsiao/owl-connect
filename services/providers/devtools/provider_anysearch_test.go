package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const anysearchTestCredentials = `{"apiKey":"test-key"}`

func newAnysearchTestExecutor(t *testing.T, handler http.HandlerFunc) *anysearchExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAnysearchExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestAnysearchSearch(t *testing.T) {
	t.Parallel()

	var path, authorization string
	var body map[string]any
	executor := newAnysearchTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, authorization = r.URL.Path, r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"code":0,"request_id":"req-1","data":{"results":[{"title":"T","url":"https://example.com","snippet":"S","content":"C"}],"metadata":{"total_results":1,"search_time_ms":12,"engine":"web"}}}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "anysearch.search",
		Input: map[string]any{
			"query":         "owl",
			"max_results":   float64(5),
			"domain":        "general",
			"content_types": []any{"web", "news"},
		},
		Credentials: anysearchTestCredentials,
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if path != "/v1/search" || authorization != "Bearer test-key" {
		t.Fatalf("request = %q %q", path, authorization)
	}
	if body["query"] != "owl" || body["max_results"] != float64(5) || body["domain"] != "general" {
		t.Fatalf("body = %#v", body)
	}
	if types := body["content_types"].([]any); len(types) != 2 {
		t.Fatalf("content_types = %#v", body["content_types"])
	}
	payload := out.(map[string]any)
	if payload["request_id"] != "req-1" {
		t.Fatalf("payload = %#v", payload)
	}
	metadata := payload["metadata"].(map[string]any)
	if metadata["total_results"] != 1 || metadata["search_time_ms"] != 12 || metadata["engine"] != "web" {
		t.Fatalf("metadata = %#v", metadata)
	}
	if len(payload["results"].([]map[string]any)) != 1 {
		t.Fatalf("results = %#v", payload["results"])
	}
}

func TestAnysearchBatchSearch(t *testing.T) {
	t.Parallel()

	var path, clientHeader string
	var body map[string]any
	executor := newAnysearchTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, clientHeader = r.URL.Path, r.Header.Get("x-anysearch-client")
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"# Results"}],"_meta":{"request_ids":["a","b"]}}}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "anysearch.batch_search",
		Input: map[string]any{
			"queries": []any{
				map[string]any{"query": "one", "domain": "general", "max_results": float64(3)},
				map[string]any{"query": "two"},
			},
		},
		Credentials: anysearchTestCredentials,
	})
	if err != nil {
		t.Fatalf("batch_search: %v", err)
	}
	if path != "/mcp" || clientHeader != anysearchClientHeader {
		t.Fatalf("request = %q %q", path, clientHeader)
	}
	params := body["params"].(map[string]any)
	if params["name"] != "batch_search" {
		t.Fatalf("params = %#v", params)
	}
	queries := params["arguments"].(map[string]any)["queries"].([]any)
	if len(queries) != 2 {
		t.Fatalf("queries = %#v", queries)
	}
	payload := out.(map[string]any)
	if payload["content"] != "# Results" {
		t.Fatalf("content = %#v", payload["content"])
	}
	if ids := payload["request_ids"].([]string); len(ids) != 2 || ids[1] != "b" {
		t.Fatalf("request_ids = %#v", payload["request_ids"])
	}
}

func TestAnysearchMCPToolError(t *testing.T) {
	t.Parallel()

	executor := newAnysearchTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"isError":true,"content":[{"type":"text","text":"invalid_api_key"}]}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "anysearch.extract",
		Input:       map[string]any{"url": "https://example.com"},
		Credentials: anysearchTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
}

func TestAnysearchInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newAnysearchTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"anysearch.search", map[string]any{}},
		{"anysearch.extract", map[string]any{"url": "ftp://example.com"}},
		{"anysearch.batch_search", map[string]any{"queries": []any{"one"}}},
		{"anysearch.search", map[string]any{"query": "owl", "content_types": "web"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    test.action,
			Input:       test.input,
			Credentials: anysearchTestCredentials,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestAnysearchUpstreamError(t *testing.T) {
	t.Parallel()

	executor := newAnysearchTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"boom"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "anysearch.search",
		Input:       map[string]any{"query": "owl"},
		Credentials: anysearchTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestAnysearchCredentialError(t *testing.T) {
	t.Parallel()

	executor := newAnysearchTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "anysearch.search",
		Input:    map[string]any{"query": "owl"},
	})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
}

func TestAnysearchPrivateCapabilityIsInputError(t *testing.T) {
	t.Parallel()

	executor := newAnysearchTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"symbol":"private_capability_not_enabled","message":"private capability is not enabled"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "anysearch.search",
		Input:       map[string]any{"query": "owl"},
		Credentials: anysearchTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
}
