package services

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
)

func TestWriterExecutor(t *testing.T) {
	t.Parallel()

	var authorization string
	var chatBody map[string]any
	server := newProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/models":
			_, _ = io.WriteString(w, `{"models":[{"id":"palmyra-x-004"}]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/chat":
			_ = json.NewDecoder(r.Body).Decode(&chatBody)
			_, _ = io.WriteString(w, `{"id":"chat-1","choices":[]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})

	executor := newWriterExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "writer.list_models",
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("list_models: %v", err)
	}
	if authorization != "Bearer secret" || len(out.(map[string]any)["models"].([]any)) != 1 {
		t.Fatalf("authorization = %q, out = %#v", authorization, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "writer.create_chat_completion",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"model": "palmyra-x-004", "messages": []any{map[string]any{"role": "user", "content": "hi"}}},
	})
	if err != nil || out.(map[string]any)["id"] != "chat-1" {
		t.Fatalf("create_chat_completion: %#v %v", out, err)
	}
	if chatBody["model"] != "palmyra-x-004" {
		t.Fatalf("chat body = %#v", chatBody)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "writer.list_models"})
	assertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "writer.create_chat_completion",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"stream": true},
	})
	assertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "writer.unknown", Credentials: `{"apiKey":"secret"}`})
	assertRuntimeCode(t, err, "action_not_found")

	for name, tc := range map[string]struct {
		status  int
		body    string
		wantErr string
	}{
		"bad request": {status: http.StatusBadRequest, body: `{"errors":[{"description":"bad model"}]}`, wantErr: "invalid_input"},
		"rate limit":  {status: http.StatusTooManyRequests, body: `{"message":"slow"}`, wantErr: "rate_limited"},
		"auth":        {status: http.StatusUnauthorized, body: `{"message":"bad key"}`, wantErr: "provider_error"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			errorServer := newProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			executor := newWriterExecutor()
			executor.client, executor.baseURL = errorServer.Client(), errorServer.URL
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "writer.create_chat_completion",
				Credentials: `{"apiKey":"secret"}`,
				Input:       map[string]any{"model": "m"},
			})
			assertRuntimeCode(t, err, tc.wantErr)
		})
	}
}
