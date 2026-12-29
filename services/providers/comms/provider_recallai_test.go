package comms

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestRecallaiActions(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Token recallai-secret" {
			t.Errorf("missing Token auth on %s", r.URL.Path)
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/bot/":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["meeting_url"] != "https://meet.example.com/abc" {
				t.Errorf("create_bot body = %#v", body)
			}
			_, _ = w.Write([]byte(`{"id":"bot-1"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/bot/":
			if r.URL.Query().Get("page") != "2" || r.URL.Query().Get("status") != "in_call" {
				t.Errorf("list_bots query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"count":1,"next":null,"previous":null,"results":[{"id":"bot-1"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/bot/bot-1/":
			_, _ = w.Write([]byte(`{"id":"bot-1"}`))
		case r.URL.Path == "/api/v1/bot/bot-1/leave_call/":
			_, _ = w.Write([]byte(`{"id":"bot-1"}`))
		case r.URL.Path == "/api/v1/bot/bot-1/delete_media/":
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	executor := NewRecallaiExecutor()
	executor.baseURL = server.URL
	credentials := `{"apiKey":"recallai-secret","region":"us-east-1"}`

	cases := []struct {
		action string
		input  map[string]any
		key    string
	}{
		{"recallai.create_bot", map[string]any{"meeting_url": "https://meet.example.com/abc"}, "bot"},
		{"recallai.list_bots", map[string]any{"page": 2, "status": []any{"in_call"}}, "bots"},
		{"recallai.get_bot", map[string]any{"id": "bot-1"}, "bot"},
		{"recallai.remove_bot_from_call", map[string]any{"id": "bot-1"}, "bot"},
		{"recallai.delete_bot_media", map[string]any{"id": "bot-1"}, "bot"},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if _, ok := out.(map[string]any)[tc.key]; !ok {
			t.Fatalf("%s: missing %s in %#v", tc.action, tc.key, out)
		}
	}
}

func TestRecallaiValidationAndErrors(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"invalid recallai-secret"}`))
	})
	executor := NewRecallaiExecutor()
	executor.baseURL = server.URL
	credentials := `{"apiKey":"recallai-secret","region":"us-east-1"}`

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "recallai.get_bot", Credentials: `{}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "recallai.create_bot", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "recallai.get_bot", Credentials: credentials, Input: map[string]any{"id": "bot-1"}})
	if err == nil || strings.Contains(err.Error(), "recallai-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "recallai.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
