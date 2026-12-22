package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestWebvizioExecutor(t *testing.T) {
	t.Parallel()

	var authorization string
	var createBody map[string]any
	deletedPath := ""
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/webhook":
			_ = json.NewDecoder(r.Body).Decode(&createBody)
			_, _ = io.WriteString(w, `{"id":12}`)
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/webhook/12":
			deletedPath = r.URL.Path
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})

	executor := NewWebvizioExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/api/v1"

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "webvizio.create_rest_hook_subscription",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"url": "https://example.com/hook", "event": "task.created"},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if authorization != "Bearer secret" || createBody["event"] != "task.created" {
		t.Fatalf("authorization = %q, body = %#v", authorization, createBody)
	}
	created := out.(map[string]any)
	if created["id"] != 12 || created["url"] != "https://example.com/hook" {
		t.Fatalf("created = %#v", created)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "webvizio.delete_rest_hook_subscription",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"id": float64(12)},
	})
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if out.(map[string]any)["deleted"] != true || deletedPath != "/api/v1/webhook/12" {
		t.Fatalf("out = %#v, path = %q", out, deletedPath)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "webvizio.delete_rest_hook_subscription",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"id": 0},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "webvizio.create_rest_hook_subscription"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "webvizio.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"slow"}`)
	})
	executor.client, executor.baseURL = errorServer.Client(), errorServer.URL+"/api/v1"
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "webvizio.create_rest_hook_subscription",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"url": "https://example.com/hook", "event": "task.created"},
	})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	invalidServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"id":"nope"}`)
	})
	executor.client, executor.baseURL = invalidServer.Client(), invalidServer.URL+"/api/v1"
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "webvizio.create_rest_hook_subscription",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"url": "https://example.com/hook", "event": "task.created"},
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
