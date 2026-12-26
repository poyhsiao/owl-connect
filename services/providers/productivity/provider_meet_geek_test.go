package productivity

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const meetGeekTestCredentials = `{"apiKey":"mg-secret"}`

func TestMeetGeekExecutorActions(t *testing.T) {
	t.Parallel()

	var lastRequest *http.Request
	status := http.StatusOK
	body := "{}"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastRequest = r
		_, _ = io.ReadAll(r.Body)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewMeetGeekExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	execute := func(action string, credentials string, input map[string]any) (any, error) {
		t.Helper()

		return executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: credentials,
		})
	}

	status, body = http.StatusOK, `{"meetings":[{"id":"m1"}],"pagination":{"next_cursor":"c2"}}`
	out, err := execute("meet_geek.list_meetings", meetGeekTestCredentials, map[string]any{"limit": 10, "cursor": "c1"})
	if err != nil {
		t.Fatalf("list_meetings: %v", err)
	}
	if lastRequest.URL.Path != "/v1/meetings" || lastRequest.URL.Query().Get("cursor") != "c1" || lastRequest.Header.Get("Authorization") != "Bearer mg-secret" {
		t.Fatalf("list_meetings request = %s %s %s", lastRequest.Method, lastRequest.URL.Path, lastRequest.URL.RawQuery)
	}
	result, _ := out.(map[string]any)
	if result["nextCursor"] != "c2" {
		t.Fatalf("list_meetings result = %#v", result)
	}

	status, body = http.StatusOK, `{"meetings":[{"id":"m2"}]}`
	if _, err := execute("meet_geek.list_team_meetings", meetGeekTestCredentials, map[string]any{"teamId": 7}); err != nil {
		t.Fatalf("list_team_meetings: %v", err)
	}
	if lastRequest.URL.Path != "/v1/teams/7/meetings" {
		t.Fatalf("list_team_meetings path = %s", lastRequest.URL.Path)
	}

	status, body = http.StatusOK, `{"id":"m1","title":"sync"}`
	if _, err := execute("meet_geek.get_meeting", meetGeekTestCredentials, map[string]any{"meetingId": "m1"}); err != nil {
		t.Fatalf("get_meeting: %v", err)
	}
	if lastRequest.URL.Path != "/v1/meetings/m1" {
		t.Fatalf("get_meeting path = %s", lastRequest.URL.Path)
	}

	status, body = http.StatusOK, `{"meeting_id":"m1","summary":"notes","ai_insights":"x"}`
	out, err = execute("meet_geek.get_summary", meetGeekTestCredentials, map[string]any{"meetingId": "m1"})
	if err != nil {
		t.Fatalf("get_summary: %v", err)
	}
	result, _ = out.(map[string]any)
	if result["summary"] != "notes" {
		t.Fatalf("get_summary = %#v", result)
	}

	status, body = http.StatusOK, `{"meeting_id":"m1","sentences":[{"text":"hi"}],"pagination":{}}`
	if _, err := execute("meet_geek.get_transcript", meetGeekTestCredentials, map[string]any{"meetingId": "m1", "limit": 5}); err != nil {
		t.Fatalf("get_transcript: %v", err)
	}
	if lastRequest.URL.Path != "/v1/meetings/m1/transcript" || lastRequest.URL.Query().Get("limit") != "5" {
		t.Fatalf("get_transcript = %s %s", lastRequest.URL.Path, lastRequest.URL.RawQuery)
	}

	status, body = http.StatusOK, `{"meeting_id":"m1","highlights":[{"text":"a"}]}`
	if _, err := execute("meet_geek.get_highlights", meetGeekTestCredentials, map[string]any{"meetingId": "m1", "type": "action"}); err != nil {
		t.Fatalf("get_highlights: %v", err)
	}
	if lastRequest.URL.Query().Get("type") != "action" {
		t.Fatalf("get_highlights query = %s", lastRequest.URL.RawQuery)
	}

	status, body = http.StatusOK, `{"topics":[]}`
	if _, err := execute("meet_geek.get_insights", meetGeekTestCredentials, map[string]any{"meetingId": "m1"}); err != nil {
		t.Fatalf("get_insights: %v", err)
	}
	if lastRequest.URL.Path != "/v1/meetings/m1/insights" {
		t.Fatalf("get_insights path = %s", lastRequest.URL.Path)
	}

	status, body = http.StatusOK, `{"share_access":[{"id":1}],"view_access":[]}`
	out, err = execute("meet_geek.list_teams", meetGeekTestCredentials, map[string]any{"region": "default"})
	if err != nil {
		t.Fatalf("list_teams: %v", err)
	}
	result, _ = out.(map[string]any)
	if len(result["shareAccess"].([]any)) != 1 {
		t.Fatalf("list_teams = %#v", result)
	}

	status, body = http.StatusUnauthorized, `{"message":"bad key mg-secret"}`
	_, err = execute("meet_geek.list_teams", meetGeekTestCredentials, nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "mg-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	status, body = http.StatusTooManyRequests, `{"message":"slow"}`
	_, err = execute("meet_geek.list_teams", meetGeekTestCredentials, nil)
	providertest.AssertRuntimeCode(t, err, "rate_limited")
	_, err = execute("meet_geek.list_teams", `{}`, nil)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = execute("meet_geek.get_meeting", meetGeekTestCredentials, nil)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = execute("meet_geek.list_team_meetings", meetGeekTestCredentials, map[string]any{"teamId": 0})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = execute("meet_geek.list_teams", meetGeekTestCredentials, map[string]any{"region": "ap"})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}
