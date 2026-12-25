package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const anthropicTestCredentials = `{"apiKey":"secret"}`

func newAnthropicTestExecutor(t *testing.T, handler http.HandlerFunc) *anthropicExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &anthropicExecutor{client: server.Client(), baseURL: server.URL}
}

func TestAnthropicListModels(t *testing.T) {
	t.Parallel()

	var gotQuery url.Values
	var gotKey, gotVersion string
	executor := newAnthropicTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/models" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		gotQuery = r.URL.Query()
		gotKey, gotVersion = r.Header.Get("x-api-key"), r.Header.Get("anthropic-version")
		_, _ = io.WriteString(w, `{"data":[{"id":"claude-sonnet"}],"has_more":false,"first_id":"claude-sonnet","last_id":null}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "anthropic.list_models",
		Credentials: anthropicTestCredentials,
		Input: map[string]any{
			"before_id": "b",
			"after_id":  "a",
			"limit":     float64(5),
		},
	})
	if err != nil {
		t.Fatalf("list_models: %v", err)
	}
	if gotKey != "secret" || gotVersion != anthropicAPIVersion {
		t.Fatalf("headers = key %q, version %q", gotKey, gotVersion)
	}
	for name, want := range map[string]string{"before_id": "b", "after_id": "a", "limit": "5"} {
		if got := gotQuery.Get(name); got != want {
			t.Errorf("query %s = %q, want %q", name, got, want)
		}
	}
	payload := out.(map[string]any)
	data := payload["data"].([]any)
	if data[0].(map[string]any)["id"] != "claude-sonnet" {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestAnthropicGetModel(t *testing.T) {
	t.Parallel()

	executor := newAnthropicTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/models/claude-sonnet" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"id":"claude-sonnet","type":"model","display_name":"Claude Sonnet"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "anthropic.get_model",
		Credentials: anthropicTestCredentials,
		Input:       map[string]any{"model_id": "claude-sonnet"},
	})
	if err != nil {
		t.Fatalf("get_model: %v", err)
	}
	if out.(map[string]any)["display_name"] != "Claude Sonnet" {
		t.Fatalf("payload = %#v", out)
	}
}

func TestAnthropicGetModelRequiresModelID(t *testing.T) {
	t.Parallel()

	executor := newAnthropicTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("invalid input must not reach the upstream")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "anthropic.get_model",
		Credentials: anthropicTestCredentials,
		Input:       map[string]any{},
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
}

func TestAnthropicGetModelRejectsPathSegments(t *testing.T) {
	t.Parallel()

	executor := newAnthropicTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("invalid input must not reach the upstream")
	})

	for _, modelID := range []string{".", "..", "../v1/models", "claude/sonnet"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "anthropic.get_model",
			Credentials: anthropicTestCredentials,
			Input:       map[string]any{"model_id": modelID},
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestAnthropicCreateMessage(t *testing.T) {
	t.Parallel()

	var gotBody map[string]any
	executor := newAnthropicTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/messages" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_, _ = io.WriteString(w, `{"id":"msg_1","type":"message","content":[{"type":"text","text":"hi"}],"usage":{"input_tokens":3,"output_tokens":1}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "anthropic.create_message",
		Credentials: anthropicTestCredentials,
		Input: map[string]any{
			"model":      "claude-sonnet",
			"max_tokens": float64(100),
			"messages":   []any{map[string]any{"role": "user", "content": "hello"}},
			"stream":     false,
		},
	})
	if err != nil {
		t.Fatalf("create_message: %v", err)
	}
	if gotBody["model"] != "claude-sonnet" || gotBody["max_tokens"] != float64(100) {
		t.Errorf("body = %#v", gotBody)
	}
	if stream, ok := gotBody["stream"].(bool); !ok || stream {
		t.Errorf("stream = %#v, want false forwarded", gotBody["stream"])
	}
	if out.(map[string]any)["id"] != "msg_1" {
		t.Fatalf("payload = %#v", out)
	}
}

func TestAnthropicCountMessageTokens(t *testing.T) {
	t.Parallel()

	executor := newAnthropicTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/messages/count_tokens" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"input_tokens":42}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "anthropic.count_message_tokens",
		Credentials: anthropicTestCredentials,
		Input: map[string]any{
			"model":    "claude-sonnet",
			"messages": []any{map[string]any{"role": "user", "content": "hello"}},
		},
	})
	if err != nil {
		t.Fatalf("count_message_tokens: %v", err)
	}
	if out.(map[string]any)["input_tokens"] != float64(42) {
		t.Fatalf("payload = %#v", out)
	}
}

func TestAnthropicCreateMessageRejectsStreaming(t *testing.T) {
	t.Parallel()

	executor := newAnthropicTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("streaming requests must not reach the upstream")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "anthropic.create_message",
		Credentials: anthropicTestCredentials,
		Input:       map[string]any{"model": "claude-sonnet", "max_tokens": float64(1), "messages": []any{}, "stream": true},
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
}

func TestAnthropicUpstreamErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		status     int
		payload    string
		wantCode   string
		wantStatus int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"error":{"type":"rate_limit_error","message":"slow down"}}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"error":{"message":"bad key secret"}}`, "provider_error", http.StatusBadGateway},
		{"forbidden", http.StatusForbidden, `{"error":{"message":"forbidden"}}`, "provider_error", http.StatusBadGateway},
		{"bad request", http.StatusBadRequest, `{"error":{"message":"bad input"}}`, "provider_error", http.StatusBadRequest},
		{"server error", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newAnthropicTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.payload)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "anthropic.list_models",
				Credentials: anthropicTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.wantCode, test.wantStatus)
			if err != nil && strings.Contains(err.Error(), "secret") {
				t.Errorf("error %q leaks the api key", err)
			}
		})
	}
}

func TestAnthropicInvalidResponses(t *testing.T) {
	t.Parallel()

	executor := newAnthropicTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `not json`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "anthropic.list_models",
		Credentials: anthropicTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestAnthropicCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newAnthropicTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("credential failures must not reach the upstream")
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "anthropic.list_models",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestAnthropicUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newAnthropicTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("unknown actions must not reach the upstream")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "anthropic.other", Credentials: anthropicTestCredentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
