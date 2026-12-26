package marketing

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func lumaTestExecutor(t *testing.T, handler http.HandlerFunc) *lumaExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLumaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestLumaExecutorActions(t *testing.T) {
	t.Parallel()
	var calls []string
	executor := lumaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		if r.Header.Get("x-luma-api-key") != "secret" {
			t.Errorf("x-luma-api-key = %q", r.Header.Get("x-luma-api-key"))
		}
		if strings.Contains(r.URL.Path, "/events/list") || strings.Contains(r.URL.Path, "/guests/list") {
			_, _ = io.WriteString(w, `{"entries":[{"id":"e1"}],"has_more":true,"next_cursor":"c2"}`)
			return
		}
		_, _ = io.WriteString(w, `{"id":"e1","name":"Demo"}`)
	})
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"luma.get_self", nil},
		{"luma.get_calendar", nil},
		{"luma.list_calendar_events", map[string]any{"after": "2026-01-01", "status": "approved", "pagination_limit": 10}},
		{"luma.get_event", map[string]any{"event_id": "evt 1"}},
		{"luma.list_event_guests", map[string]any{"event_id": "evt 1", "approval_status": "approved"}},
		{"luma.get_event_guest", map[string]any{"event_id": "evt 1", "id": "g1"}},
	}
	for _, test := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		})
		if err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
		if _, ok := out.(map[string]any); !ok {
			t.Fatalf("%s output = %#v", test.action, out)
		}
	}
	want := "GET /v1/users/get-self,GET /v1/calendars/get,GET /v1/calendars/events/list?after=2026-01-01&pagination_limit=10&status=approved,GET /v1/events/get?event_id=evt+1,GET /v1/events/guests/list?approval_status=approved&event_id=evt+1,GET /v1/events/guests/get?event_id=evt+1&id=g1"
	if strings.Join(calls, ",") != want {
		t.Fatalf("calls = %v, want %s", calls, want)
	}
}

func TestLumaExecutorValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := lumaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "bad", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "luma.get_self", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, test := range []struct {
		action string
		input  map[string]any
		code   string
	}{
		{"luma.list_event_guests", nil, "invalid_input"},
		{"luma.get_event_guest", map[string]any{"event_id": "e1"}, "invalid_input"},
		{"luma.list_calendar_events", map[string]any{"status": "unknown"}, "invalid_input"},
		{"luma.unknown", nil, "action_not_found"},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	executor = lumaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"slow down secret"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "luma.get_self", Credentials: `{"apiKey":"secret"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("credential leaked in error: %v", err)
	}
}
