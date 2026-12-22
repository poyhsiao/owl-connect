package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const edenAITestCredentials = `{"apiKey":"secret"}`

func newEdenAITestExecutor(t *testing.T, handler http.HandlerFunc) *EdenAIExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &EdenAIExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestEdenAIListModels(t *testing.T) {
	t.Parallel()

	executor := newEdenAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/models" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Fatalf("Authorization = %q", got)
		}
		_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"openai/gpt-4o-mini"}]}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "edenai.list_models",
		Credentials: edenAITestCredentials,
		Input:       map[string]any{},
	})
	if err != nil {
		t.Fatalf("list_models: %v", err)
	}

	if data := out.(map[string]any)["data"].([]any); len(data) != 1 {
		t.Fatalf("data = %#v", data)
	}
}

func TestEdenAICreateChatCompletion(t *testing.T) {
	t.Parallel()

	var body map[string]any
	executor := newEdenAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/chat/completions" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		_, _ = w.Write([]byte(`{"id":"cmpl-1","object":"chat.completion","created":1,"model":"openai/gpt-4o-mini","choices":[],"cost":0.01}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "edenai.create_chat_completion",
		Credentials: edenAITestCredentials,
		Input: map[string]any{
			"model":       "openai/gpt-4o-mini",
			"messages":    []any{map[string]any{"role": "user", "content": "hi"}},
			"temperature": float64(0.2),
		},
	})
	if err != nil {
		t.Fatalf("create_chat_completion: %v", err)
	}

	if body["model"] != "openai/gpt-4o-mini" || body["temperature"] != float64(0.2) {
		t.Fatalf("body = %#v", body)
	}
	if out.(map[string]any)["cost"] != float64(0.01) {
		t.Fatalf("output = %#v", out)
	}
}

func TestEdenAIRejectsStreaming(t *testing.T) {
	t.Parallel()

	executor := newEdenAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "edenai.create_chat_completion",
		Credentials: edenAITestCredentials,
		Input:       map[string]any{"model": "m", "messages": []any{}, "stream": true},
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
}

func TestEdenAICredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newEdenAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "edenai.list_models",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestEdenAIUpstreamErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		status int
		body   string
		code   string
		want   int
	}{
		{status: http.StatusTooManyRequests, body: `{"error":{"message":"slow down"}}`, code: "rate_limited", want: http.StatusTooManyRequests},
		{status: http.StatusUnauthorized, body: `{"error":{"message":"bad key"}}`, code: "provider_error", want: http.StatusBadGateway},
		{status: http.StatusForbidden, body: `{}`, code: "provider_error", want: http.StatusBadGateway},
		{status: http.StatusBadRequest, body: `{"detail":"bad"}`, code: "provider_error", want: http.StatusBadRequest},
		{status: http.StatusNotFound, body: `{"message":"missing"}`, code: "provider_error", want: http.StatusNotFound},
		{status: http.StatusInternalServerError, body: `oops`, code: "provider_error", want: http.StatusBadGateway},
	}
	for _, tc := range cases {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			t.Parallel()

			executor := newEdenAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "edenai.list_models",
				Credentials: edenAITestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}
}

func TestEdenAIInvalidResponses(t *testing.T) {
	t.Parallel()

	for name, body := range map[string]string{
		"invalid json": `not json`,
		"empty":        ``,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			executor := newEdenAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(body))
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "edenai.list_models",
				Credentials: edenAITestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
		})
	}
}

func TestEdenAIUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newEdenAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "edenai.other",
		Credentials: edenAITestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
