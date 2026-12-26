package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const teamupTestCredentials = `{"apiKey":"tup-secret"}`

func newTeamupTestExecutor(t *testing.T, handler http.HandlerFunc) *teamupExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTeamupExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTeamupActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action   string
		input    map[string]any
		method   string
		wantPath string
		response string
	}{
		{action: "teamup.list_events", input: map[string]any{"calendarKey": "cal", "timezone": "UTC"}, method: http.MethodGet, wantPath: "/cal/events?tz=UTC", response: `{"events":[{"id":"e1"}]}`},
		{action: "teamup.get_event", input: map[string]any{"calendarKey": "cal", "eventId": "e1"}, method: http.MethodGet, wantPath: "/cal/events/e1", response: `{"event":{"id":"e1"}}`},
		{action: "teamup.create_event", input: map[string]any{"calendarKey": "cal", "title": "Meet", "startDateTime": "2026-01-01T10:00:00", "endDateTime": "2026-01-01T11:00:00", "subcalendarIds": []any{"s1"}}, method: http.MethodPost, wantPath: "/cal/events", response: `{"event":{"id":"e2"}}`},
		{action: "teamup.update_event", input: map[string]any{"calendarKey": "cal", "eventId": "e1", "title": "New"}, method: http.MethodPut, wantPath: "/cal/events/e1", response: `{"event":{"id":"e1","title":"New"},"undo_id":"u1"}`},
		{action: "teamup.delete_event", input: map[string]any{"calendarKey": "cal", "eventId": "e1"}, method: http.MethodDelete, wantPath: "/cal/events/e1", response: `{"undo_id":"u2"}`},
		{action: "teamup.list_subcalendars", input: map[string]any{"calendarKey": "cal"}, method: http.MethodGet, wantPath: "/cal/subcalendars", response: `{"subcalendars":[{"id":"s1"}]}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTeamupTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if tc.action == "teamup.update_event" && r.Method == http.MethodGet {
					if r.URL.RequestURI() != "/cal/events/e1" {
						t.Errorf("GET request = %s", r.URL.RequestURI())
					}
					_, _ = w.Write([]byte(`{"event":{"id":"e1","title":"Old"}}`))
					return
				}
				if r.Method != tc.method || r.URL.RequestURI() != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), tc.method, tc.wantPath)
				}
				if got := r.Header.Get("teamup-token"); got != "tup-secret" {
					t.Errorf("teamup-token = %q", got)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: teamupTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestTeamupValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newTeamupTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"tup-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "teamup.list_subcalendars", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "teamup.list_subcalendars", Credentials: teamupTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "teamup.update_event", Credentials: teamupTestCredentials, Input: map[string]any{"calendarKey": "cal", "eventId": "e1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "teamup.list_subcalendars", Credentials: teamupTestCredentials, Input: map[string]any{"calendarKey": "cal"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tup-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "teamup.unknown", Credentials: teamupTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
