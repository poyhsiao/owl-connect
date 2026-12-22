package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestKeenableExecutorSearchAndFetch(t *testing.T) {
	t.Parallel()
	type keenableRequest struct {
		method, path, query, title, apiKey, body string
	}
	var requests []keenableRequest
	status := http.StatusOK
	body := `{"query":"golang","mode":"pro","results":[{"title":"Go","url":"https://go.dev"}]}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		requests = append(requests, keenableRequest{
			method: r.Method,
			path:   r.URL.Path,
			query:  r.URL.RawQuery,
			title:  r.Header.Get("x-keenable-title"),
			apiKey: r.Header.Get("x-api-key"),
			body:   string(raw),
		})
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewKeenableExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "keenable.search",
		Input:    map[string]any{"query": "golang", "mode": "pro", "max_results": float64(5)},
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if record := out.(map[string]any); record["query"] != "golang" {
		t.Fatalf("out = %#v", out)
	}
	last := requests[len(requests)-1]
	if last.method != http.MethodPost || last.path != "/v1/search/public" {
		t.Fatalf("keyless search request = %#v", last)
	}
	if last.title != "OpenConnector" || last.apiKey != "" {
		t.Fatalf("keyless search headers = %#v", last)
	}
	var sent map[string]any
	if err := json.Unmarshal([]byte(last.body), &sent); err != nil || sent["query"] != "golang" ||
		sent["max_results"] != float64(5) {
		t.Fatalf("search body = %s (err %v)", last.body, err)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "keenable.search",
		Input:       map[string]any{"query": "golang"},
		Credentials: `{"apiKey":"k-123"}`,
	}); err != nil {
		t.Fatalf("keyed search: %v", err)
	}
	last = requests[len(requests)-1]
	if last.path != "/v1/search" || last.apiKey != "k-123" {
		t.Fatalf("keyed search request = %#v", last)
	}

	body = `{"url":"https://example.com/page","content":"# Hi","title":"Example"}`
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "keenable.fetch",
		Input:    map[string]any{"url": "https://example.com/page", "max_chars": float64(100), "live": true},
	})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if record := out.(map[string]any); record["content"] != "# Hi" {
		t.Fatalf("out = %#v", out)
	}
	last = requests[len(requests)-1]
	if last.method != http.MethodGet || last.path != "/v1/fetch/public" {
		t.Fatalf("fetch request = %#v", last)
	}
	query, err := url.ParseQuery(last.query)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if query.Get("url") != "https://example.com/page" || query.Get("max_chars") != "100" ||
		query.Get("live") != "true" {
		t.Fatalf("fetch query = %s", last.query)
	}

	for _, tt := range []struct {
		action string
		input  map[string]any
	}{
		{"keenable.search", map[string]any{}},
		{"keenable.search", map[string]any{"query": "x", "mode": "fast"}},
		{"keenable.search", map[string]any{"query": "x", "max_results": float64(0)}},
		{"keenable.search", map[string]any{"query": "x", "max_results": float64(51)}},
		{"keenable.search", map[string]any{"query": "x", "snippet_max_length": float64(179)}},
		{"keenable.fetch", map[string]any{}},
		{"keenable.fetch", map[string]any{"url": "https://example.com", "max_chars": float64(0)}},
		{"keenable.fetch", map[string]any{"url": "https://example.com", "prompt": strings.Repeat("a", 2001)}},
	} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: tt.action, Input: tt.input})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "keenable.search", Input: map[string]any{"query": "x"}, Credentials: "not-json"},
	)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "keenable.missing"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	status, body = http.StatusTooManyRequests, `{"message":"slow down"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "keenable.search", Input: map[string]any{"query": "x"}})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusUnauthorized, `{"error":"bad key"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "keenable.search", Input: map[string]any{"query": "x"}})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusBadGateway ||
		runtimeError.Message != "bad key" {
		t.Fatalf("401 error = %v", err)
	}

	status, body = http.StatusInternalServerError, ``
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "keenable.search", Input: map[string]any{"query": "x"}})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusOK, `[]`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "keenable.search", Input: map[string]any{"query": "x"}})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
