package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestTinyurlExecutor(t *testing.T) {
	t.Parallel()

	var authorization string
	var createBody map[string]any
	var listQuery string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/create":
			_ = json.NewDecoder(r.Body).Decode(&createBody)
			_, _ = io.WriteString(w, `{"data":{"tiny_url":"https://tinyurl.com/abc","alias":"abc","domain":"tinyurl.com","url":"https://example.com","tags":["x"],"created_at":"2026-01-01"}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/urls/available":
			listQuery = r.URL.RawQuery
			_, _ = io.WriteString(w, `{"data":{"data":[{"tiny_url":"https://tinyurl.com/abc","alias":"abc","domain":"tinyurl.com","created_at":"2026-01-01"}],"page":1,"limit":1,"total":1}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})

	executor := NewTinyurlExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "tinyurl.create_short_url",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"url": "https://example.com", "tags": []any{"x", 1}},
	})
	if err != nil {
		t.Fatalf("create_short_url: %v", err)
	}
	if authorization != "Bearer secret" || createBody["url"] != "https://example.com" {
		t.Fatalf("authorization = %q, body = %#v", authorization, createBody)
	}
	if tags := createBody["tags"].([]any); len(tags) != 1 || tags[0] != "x" {
		t.Fatalf("tags = %#v", createBody["tags"])
	}
	if out.(map[string]any)["tiny_url"] != "https://tinyurl.com/abc" {
		t.Fatalf("out = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "tinyurl.list_urls",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"type": "available", "page": float64(1), "limit": float64(1)},
	})
	if err != nil {
		t.Fatalf("list_urls: %v", err)
	}
	if listQuery != "limit=1&page=1" {
		t.Fatalf("query = %q", listQuery)
	}
	items := out.(map[string]any)["data"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["archived"] != false {
		t.Fatalf("items = %#v", items)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "tinyurl.list_urls",
		Credentials: `{"apiKey":"secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tinyurl.create_short_url"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tinyurl.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = io.WriteString(w, `{"errors":[{"message":"alias taken"}]}`)
	})
	executor.client, executor.baseURL = errorServer.Client(), errorServer.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "tinyurl.create_short_url",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"url": "https://example.com"},
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	invalidServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"data":{"data":"nope"}}`)
	})
	executor.client, executor.baseURL = invalidServer.Client(), invalidServer.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "tinyurl.list_urls",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"type": "available"},
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
