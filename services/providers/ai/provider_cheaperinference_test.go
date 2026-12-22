package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"app/services/contract"
	"app/services/providers/providertest"
)

type cheaperInferenceDeadlineTransport struct {
	base      http.RoundTripper
	deadlines chan<- time.Duration
}

func (t cheaperInferenceDeadlineTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	deadline, _ := request.Context().Deadline()
	t.deadlines <- time.Until(deadline)

	return t.base.RoundTrip(request)
}

func TestCheaperInferenceInferenceTimeout(t *testing.T) {
	t.Parallel()

	deadlines := make(chan time.Duration, 2)
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"id":"ok","data":[]}`)
	})
	executor := NewCheaperInferenceExecutor()
	executor.client = &http.Client{Transport: cheaperInferenceDeadlineTransport{
		base:      server.Client().Transport,
		deadlines: deadlines,
	}}
	executor.baseURL = server.URL + "/v1"

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "cheaperinference.list_models",
		Credentials: `{"apiKey":"secret"}`,
	}); err != nil {
		t.Fatalf("list_models: %v", err)
	}
	if remaining := <-deadlines; remaining <= 0 || remaining > 30*time.Second {
		t.Fatalf("list_models deadline = %v, want the shared 30s default", remaining)
	}

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "cheaperinference.create_chat_completion",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"model": "m1"},
	}); err != nil {
		t.Fatalf("create_chat_completion: %v", err)
	}
	if remaining := <-deadlines; remaining < 4*time.Minute || remaining > 5*time.Minute {
		t.Fatalf("inference deadline = %v, want 5m", remaining)
	}
}

func TestCheaperInferenceExecutor(t *testing.T) {
	t.Parallel()

	var authorization string
	var anthropicVersion string
	var chatBody map[string]any
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		anthropicVersion = r.Header.Get("anthropic-version")
		switch r.URL.Path {
		case "/v1/models":
			_, _ = io.WriteString(w, `{"data":[{"id":"m1"}]}`)
		case "/v1/chat/completions":
			_ = json.NewDecoder(r.Body).Decode(&chatBody)
			_, _ = io.WriteString(w, `{"id":"chat-1","choices":[]}`)
		case "/v1/messages":
			_, _ = io.WriteString(w, `{"id":"msg-1","content":[]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"message":"missing"}}`)
		}
	})

	executor := NewCheaperInferenceExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/v1"

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "cheaperinference.list_models",
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("list_models: %v", err)
	}
	if authorization != "Bearer secret" || len(out.(map[string]any)["data"].([]any)) != 1 {
		t.Fatalf("authorization = %q, out = %#v", authorization, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "cheaperinference.create_chat_completion",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"model": "m1", "messages": []any{map[string]any{"role": "user", "content": "hi"}}},
	})
	if err != nil || out.(map[string]any)["id"] != "chat-1" {
		t.Fatalf("create_chat_completion: %#v %v", out, err)
	}
	if chatBody["model"] != "m1" {
		t.Fatalf("chat body = %#v", chatBody)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "cheaperinference.create_message",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"model": "m1", "max_tokens": 10, "messages": []any{}},
	})
	if err != nil || out.(map[string]any)["id"] != "msg-1" {
		t.Fatalf("create_message: %#v %v", out, err)
	}
	if anthropicVersion != "2023-06-01" {
		t.Fatalf("anthropic-version = %q", anthropicVersion)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "cheaperinference.create_chat_completion",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"stream": true},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "cheaperinference.list_models"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "cheaperinference.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":{"message":"slow"}}`)
	})
	executor.client, executor.baseURL = errorServer.Client(), errorServer.URL+"/v1"
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "cheaperinference.list_models", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "rate_limited")
}
