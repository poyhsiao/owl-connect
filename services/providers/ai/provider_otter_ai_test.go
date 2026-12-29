package ai

import (
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const otterAICredentials = `{"apiKey":"otter-secret"}`

func newOtterAITestExecutor(t *testing.T, handler http.HandlerFunc) *otterAIExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOtterAIExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor
}

func TestOtterAIActions(t *testing.T) {
	t.Parallel()

	executor := newOtterAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer otter-secret" {
			t.Errorf("missing bearer auth")
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/workspace":
			_, _ = w.Write([]byte(`{"data":{"id":"w1","name":"Team"},"meta":{}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/channels":
			_, _ = w.Write([]byte(`{"data":[{"id":"ch1"}],"meta":{}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/channels/ch1/members":
			_, _ = w.Write([]byte(`{"data":[{"id":"u1"}],"meta":{}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/conversations":
			if r.URL.Query().Get("include_shared") != "true" || r.URL.Query().Get("limit") != "2" {
				t.Errorf("query = %q", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"data":[{"id":"c1"}],"meta":{"has_more":true,"next_cursor":"cur2"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/conversations/c1":
			if r.URL.Query().Get("include") != "transcript,summary" {
				t.Errorf("query = %q", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"data":{"id":"c1","relationships":{"owner":{"id":"u1"}}},"meta":{}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/conversations/c1/audio":
			_, _ = w.Write([]byte(`{"data":{"url":"https://audio.example.com/c1.mp3"},"meta":{}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"detail":"missing"}`))
		}
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"otter_ai.get_workspace", map[string]any{}},
		{"otter_ai.list_channels", map[string]any{}},
		{"otter_ai.list_channel_members", map[string]any{"channelId": "ch1"}},
		{"otter_ai.list_conversations", map[string]any{"includeShared": true, "limit": 2}},
		{"otter_ai.get_conversation", map[string]any{"conversationId": "c1", "include": []any{"transcript", "summary"}}},
		{"otter_ai.get_conversation_audio", map[string]any{"conversationId": "c1"}},
	} {
		out, err := executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: otterAICredentials,
		})
		if err != nil || out == nil {
			t.Fatalf("%s: %v, out=%v", tc.action, err, out)
		}
	}
}

func TestOtterAIValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOtterAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"otter-secret rejected"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"otter_ai.list_channel_members", map[string]any{}},
		{"otter_ai.get_conversation_audio", map[string]any{}},
		{"otter_ai.get_conversation", map[string]any{"conversationId": "c1"}},
		{"otter_ai.get_conversation", map[string]any{"conversationId": "c1", "include": "transcript"}},
	} {
		_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: otterAICredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	for _, bad := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: "otter_ai.get_workspace", Credentials: bad,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}

	_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "otter_ai.get_workspace", Credentials: otterAICredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "otter-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "otter_ai.unknown", Credentials: otterAICredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newOtterAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"detail":"slow down"}`))
	})
	_, err = limited.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "otter_ai.get_workspace", Credentials: otterAICredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
