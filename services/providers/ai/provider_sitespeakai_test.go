package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const sitespeakaiTestCredentials = `{"apiKey":"ss-secret"}`

func newSitespeakaiTestExecutor(t *testing.T, handler http.HandlerFunc) *sitespeakaiExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSitespeakaiExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSitespeakaiActions(t *testing.T) {
	t.Parallel()
	var gotMethod, gotPath, gotAuth, gotQuery, gotBody string
	executor := newSitespeakaiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotAuth, gotQuery = r.Method, r.URL.Path, r.Header.Get("Authorization"), r.URL.RawQuery
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		raw, _ := json.Marshal(body)
		gotBody = string(raw)
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if gotPath == "/me" {
			_, _ = w.Write([]byte(`{"user":{"id":1}}`))
			return
		}
		if gotPath == "/me/chatbots" || (r.Method == http.MethodGet && (strings.HasSuffix(gotPath, "/sources") || strings.HasSuffix(gotPath, "/prompts") || strings.HasSuffix(gotPath, "/conversations") || strings.HasSuffix(gotPath, "/leads") || strings.HasSuffix(gotPath, "/finetunes"))) {
			_, _ = w.Write([]byte(`[{"id":"cb1"}]`))
			return
		}
		if strings.Contains(gotPath, "/query") || strings.Contains(gotPath, "/finetunes") {
			_, _ = w.Write([]byte(`{"answer":"hi"}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"cb1"}`))
	})

	for _, tc := range []struct {
		action, method, path string
		input                map[string]any
	}{
		{"sitespeakai.get_current_user", http.MethodGet, "/me", nil},
		{"sitespeakai.list_chatbots", http.MethodGet, "/me/chatbots", nil},
		{"sitespeakai.get_chatbot", http.MethodGet, "/cb1", map[string]any{"chatbot_id": "cb1"}},
		{"sitespeakai.list_sources", http.MethodGet, "/cb1/sources", map[string]any{"chatbot_id": "cb1"}},
		{"sitespeakai.list_suggested_messages", http.MethodGet, "/cb1/prompts", map[string]any{"chatbot_id": "cb1"}},
		{"sitespeakai.list_conversations", http.MethodGet, "/cb1/conversations", map[string]any{"chatbot_id": "cb1", "limit": float64(5)}},
		{"sitespeakai.list_leads", http.MethodGet, "/cb1/leads", map[string]any{"chatbot_id": "cb1"}},
		{"sitespeakai.query_chatbot", http.MethodPost, "/cb1/query", map[string]any{"chatbot_id": "cb1", "prompt": "hello"}},
		{"sitespeakai.list_updated_answers", http.MethodGet, "/cb1/finetunes", map[string]any{"chatbot_id": "cb1"}},
		{"sitespeakai.upsert_updated_answer", http.MethodPost, "/cb1/finetunes", map[string]any{"chatbot_id": "cb1", "question": "q", "suggested_answer": "a"}},
		{"sitespeakai.delete_updated_answer", http.MethodDelete, "/cb1/finetunes/f1", map[string]any{"chatbot_id": "cb1", "finetune_id": "f1"}},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: sitespeakaiTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if gotMethod != tc.method || gotPath != tc.path || gotAuth != "Bearer ss-secret" {
			t.Fatalf("%s got %s %s auth=%s", tc.action, gotMethod, gotPath, gotAuth)
		}
		if out == nil {
			t.Fatalf("%s out=nil", tc.action)
		}
		if tc.action == "sitespeakai.list_conversations" && !strings.Contains(gotQuery, "limit=5") {
			t.Fatalf("query=%s", gotQuery)
		}
		if tc.action == "sitespeakai.query_chatbot" && !strings.Contains(gotBody, `"prompt":"hello"`) {
			t.Fatalf("body=%s", gotBody)
		}
	}
}

func TestSitespeakaiValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSitespeakaiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad ss-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sitespeakai.get_chatbot", Credentials: sitespeakaiTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sitespeakai.query_chatbot", Input: map[string]any{"chatbot_id": "cb1"}, Credentials: sitespeakaiTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sitespeakai.get_current_user", Credentials: sitespeakaiTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "ss-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "sitespeakai.get_current_user", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sitespeakai.unknown", Credentials: sitespeakaiTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
