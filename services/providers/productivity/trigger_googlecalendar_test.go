package productivity

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"app/models"
	"app/services/contract"
)

func googlecalendarTestExecutor(t *testing.T, handler http.HandlerFunc) *GooglecalendarTriggerExecutor {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	executor := NewGooglecalendarTriggerExecutor()
	executor.baseURL = server.URL
	executor.client = server.Client()
	return executor
}

func googlecalendarTestConfig() map[string]any {
	return map[string]any{
		"calendarId":       "primary",
		"changes":          []any{"created", "updated", "cancelled"},
		"matchTerm":        "standup",
		"maxEventsPerPoll": float64(100),
	}
}

func TestGooglecalendarTriggerSeedPollAndFailures(t *testing.T) {
	ctx := context.Background()
	credentials := `{"accessToken":"gc-token"}`
	config := googlecalendarTestConfig()

	executor := googlecalendarTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer gc-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/calendars/primary/events" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("content-type", "application/json")
		if r.URL.Query().Get("syncToken") == "expired" {
			w.WriteHeader(http.StatusGone)
			return
		}
		if r.URL.Query().Get("syncToken") == "" {
			_, _ = w.Write([]byte(`{"nextSyncToken":"sync-1"}`))
			return
		}
		_, _ = w.Write([]byte(`{"nextSyncToken":"sync-2","items":[
			{"id":"e1","status":"confirmed","created":"2026-01-01T00:00:00Z","updated":"2026-01-01T00:00:00Z","summary":"Daily standup","description":"sync","start":{"dateTime":"2026-01-02T09:00:00Z"},"end":{"dateTime":"2026-01-02T09:15:00Z"},"attendees":[{"email":"dev@example.com"}]},
			{"id":"e2","status":"cancelled","updated":"2026-01-02T00:00:00Z","summary":"Other meeting"},
			{"id":"e3","status":"confirmed","summary":"Irrelevant"}
		]}`))
	})
	call := func(checkpoint any) (any, error) {
		return executor.Execute(ctx, contract.TriggerExecuteRequest{
			TriggerID: "googlecalendar.on_event_changed", Operation: models.TriggerRead,
			Credentials: credentials, Input: map[string]any{"config": config, "checkpoint": checkpoint},
		})
	}

	seed, err := call(nil)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	seedCP := seed.(map[string]any)["checkpoint"].(map[string]any)
	if seedCP["syncToken"] != "sync-1" || seedCP["calendarId"] != "primary" {
		t.Fatalf("seed = %+v", seed)
	}

	read, err := call(seedCP)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	out := read.(map[string]any)
	events := out["events"].([]any)
	if len(events) != 1 || out["filtered"] != 2 {
		t.Fatalf("events = %d filtered = %v", len(events), out["filtered"])
	}
	payload := events[0].(map[string]any)["payload"].(map[string]any)
	if payload["changeType"] != "created" || payload["summary"] != "Daily standup" || payload["created"] != "2026-01-01T00:00:00.000Z" {
		t.Fatalf("payload = %+v", payload)
	}
	if out["checkpoint"].(map[string]any)["syncToken"] != "sync-2" {
		t.Fatalf("checkpoint = %+v", out["checkpoint"])
	}

	if _, err := call(map[string]any{"syncToken": "expired", "calendarId": "primary"}); err == nil || !triggerPollIsPermanent(err) {
		t.Fatalf("expired sync token err = %v", err)
	}
	if _, err := call(map[string]any{}); err == nil || !triggerPollIsPermanent(err) {
		t.Fatalf("invalid checkpoint err = %v", err)
	}
	if _, err := executor.Execute(ctx, contract.TriggerExecuteRequest{
		TriggerID: "googlecalendar.on_event_changed", Operation: models.TriggerRead,
		Credentials: `{"accessToken":"wrong"}`, Input: map[string]any{"config": config},
	}); err == nil || !triggerPollIsConnection(err) {
		t.Fatalf("bad credentials err = %v", err)
	}
}
