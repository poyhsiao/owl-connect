package productivity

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

const lessonspaceTestCredentials = `{"apiKey":"lesson-secret","organisationId":"org-1"}`

func newLessonspaceTestExecutor(t *testing.T, handler http.HandlerFunc) *lessonspaceExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLessonspaceExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestLessonspaceSessions(t *testing.T) {
	t.Parallel()

	executor := newLessonspaceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Organisation lesson-secret" {
			t.Errorf("authorization=%q", r.Header.Get("authorization"))
		}
		switch r.URL.Path {
		case "/organisations/org-1/sessions/":
			if r.URL.Query().Get("search") != "math" || r.URL.Query()["user"][0] != "u1" {
				t.Errorf("query=%v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `[{"uuid":"s1","name":"Math"}]`)
		case "/organisations/org-1/sessions/s1/":
			_, _ = io.WriteString(w, `{"uuid":"s1","name":"Math"}`)
		case "/organisations/org-1/sessions/s1/playback/":
			_, _ = io.WriteString(w, `{"recording_url":"https://example.com/rec.mp4"}`)
		case "/spaces/launch/":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["id"] != "space-1" {
				t.Errorf("body=%#v", body)
			}
			_, _ = io.WriteString(w, `{"client_url":"https://example.com/s","api_base":"https://api","room_id":"r1","secret":"s","session_id":"sess","user_id":7,"room_settings":{}}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "lessonspace.list_organisation_sessions",
		Input:       map[string]any{"search": "math", "user": []any{"u1"}},
		Credentials: lessonspaceTestCredentials,
	})
	if err != nil || len(out.(map[string]any)["sessions"].([]any)) != 1 {
		t.Fatalf("list_organisation_sessions: %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lessonspace.get_organisation_session",
		Input:    map[string]any{"session_uuid": "s1"}, Credentials: lessonspaceTestCredentials,
	})
	if err != nil || out.(map[string]any)["session"].(map[string]any)["uuid"] != "s1" {
		t.Fatalf("get_organisation_session: %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lessonspace.get_session_recording_url",
		Input:    map[string]any{"session_uuid": "s1"}, Credentials: lessonspaceTestCredentials,
	})
	if err != nil || out.(map[string]any)["recordingUrl"] != "https://example.com/rec.mp4" {
		t.Fatalf("get_session_recording_url: %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lessonspace.create_unified_space",
		Input:    map[string]any{"id": "space-1"}, Credentials: lessonspaceTestCredentials,
	})
	if err != nil || out.(map[string]any)["roomId"] != "r1" {
		t.Fatalf("create_unified_space: %#v, %v", out, err)
	}
}

func TestLessonspaceValidationCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newLessonspaceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"detail":"oops lesson-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lessonspace.get_organisation_session", Input: map[string]any{}, Credentials: lessonspaceTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lessonspace.create_unified_space", Input: map[string]any{}, Credentials: lessonspaceTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lessonspace.list_organisation_sessions", Credentials: `{"apiKey":"k"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lessonspace.list_organisation_sessions", Credentials: lessonspaceTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "lesson-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error not redacted: %v", err)
	}
}
