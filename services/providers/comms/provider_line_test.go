package comms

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

const lineTestCredentials = `{"apiKey":"line-secret"}`

func newLineTestExecutor(t *testing.T, handler http.HandlerFunc) *lineExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLineExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestLineActions(t *testing.T) {
	t.Parallel()

	executor := newLineTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer line-secret" {
			t.Errorf("authorization=%q", r.Header.Get("authorization"))
		}
		switch r.URL.Path {
		case "/v2/bot/info":
			_, _ = io.WriteString(w, `{"basicId":"@bot","displayName":"Bot","userId":"u1"}`)
		case "/v2/bot/profile/u1":
			_, _ = io.WriteString(w, `{"userId":"u1","displayName":"Ada"}`)
		case "/v2/bot/message/push":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["to"] != "u1" || body["messages"].([]any)[0].(map[string]any)["text"] != "hi" {
				t.Errorf("body=%#v", body)
			}
			if r.Header.Get("x-line-retry-key") != "retry-1" {
				t.Errorf("retry=%q", r.Header.Get("x-line-retry-key"))
			}
			_, _ = io.WriteString(w, `{"sentMessages":[{"id":"m1"}]}`)
		case "/v2/bot/message/multicast":
			_, _ = io.WriteString(w, `{}`)
		case "/v2/bot/message/broadcast":
			_, _ = io.WriteString(w, `{}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	})

	for _, action := range []string{
		"line.get_bot_info", "line.get_profile", "line.send_push_text",
		"line.send_multicast_text", "line.send_broadcast_text",
	} {
		input := map[string]any{}
		switch action {
		case "line.get_profile":
			input["userId"] = "u1"
		case "line.send_push_text":
			input["to"] = "u1"
			input["texts"] = []any{"hi"}
			input["retryKey"] = "retry-1"
		case "line.send_multicast_text":
			input["to"] = []any{"u1"}
			input["texts"] = []any{"hi"}
		case "line.send_broadcast_text":
			input["texts"] = []any{"hi"}
		}
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Input: input, Credentials: lineTestCredentials,
		}); err != nil {
			t.Errorf("%s: %v", action, err)
		}
	}
}

func TestLineInputCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newLineTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"message":"bad line-secret"}`)
	})

	for _, req := range []contract.ExecuteRequest{
		{ActionID: "line.get_profile", Credentials: lineTestCredentials},
		{ActionID: "line.send_push_text", Input: map[string]any{"to": "u1"}, Credentials: lineTestCredentials},
		{ActionID: "line.send_broadcast_text", Credentials: lineTestCredentials},
	} {
		_, err := executor.Execute(context.Background(), req)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "line.get_bot_info", Credentials: `{}`,
	})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "line.get_bot_info", Credentials: lineTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "line-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error not redacted: %v", err)
	}
}
