package productivity

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"app/models"
	"app/services/contract"
)

func gmailTestExecutor(t *testing.T, handler http.HandlerFunc) *GmailTriggerExecutor {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	executor := NewGmailTriggerExecutor()
	executor.baseURL = server.URL
	executor.client = server.Client()
	return executor
}

func gmailTestConfig() map[string]any {
	return map[string]any{
		"includeDrafts":       false,
		"includeSpamAndTrash": false,
		"labelNamesOrIds":     []any{"INBOX"},
		"maxMessagesPerPoll":  float64(25),
		"readStatus":          "All",
		"search":              "",
		"sender":              "",
	}
}

func TestGmailTriggerSeedPollAndFailures(t *testing.T) {
	ctx := context.Background()
	credentials := `{"accessToken":"gm-token"}`
	config := gmailTestConfig()

	executor := gmailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer gm-token" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("content-type", "application/json")
		switch r.URL.Path {
		case "/users/me/profile":
			_, _ = w.Write([]byte(`{"historyId":"100"}`))
		case "/users/me/labels":
			_, _ = w.Write([]byte(`{"labels":[{"id":"INBOX","name":"INBOX"}]}`))
		case "/users/me/history":
			switch r.URL.Query().Get("startHistoryId") {
			case "expired":
				w.WriteHeader(http.StatusNotFound)
			case "100":
				_, _ = w.Write([]byte(`{"historyId":"110","history":[{"messagesAdded":[{"message":{"id":"m1"}},{"message":{"id":"m2"}}]}]}`))
			default:
				w.WriteHeader(http.StatusBadRequest)
			}
		case "/users/me/messages/m1":
			_, _ = w.Write([]byte(`{"id":"m1","threadId":"t1","historyId":"105","internalDate":"1767225600000","labelIds":["INBOX","UNREAD"],"payload":{"headers":[{"name":"From","value":"a@example.com"},{"name":"To","value":"b@example.com"},{"name":"Subject","value":"Hello"},{"name":"Date","value":"Wed, 31 Dec 2025 12:00:00 +0000"}]}}`))
		case "/users/me/messages/m2":
			_, _ = w.Write([]byte(`{"id":"m2","threadId":"t2","labelIds":["SPAM"],"payload":{"headers":[]}}`))
		default:
			http.NotFound(w, r)
		}
	})
	call := func(checkpoint any) (any, error) {
		return executor.Execute(ctx, contract.TriggerExecuteRequest{
			TriggerID: "gmail.on_message_received", Operation: models.TriggerRead,
			Credentials: credentials, Input: map[string]any{"config": config, "checkpoint": checkpoint},
		})
	}

	seed, err := call(nil)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	seedCP := seed.(map[string]any)["checkpoint"].(map[string]any)
	if seedCP["historyId"] != "100" || len(seed.(map[string]any)["events"].([]any)) != 0 {
		t.Fatalf("seed = %+v", seed)
	}

	read, err := call(seedCP)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	out := read.(map[string]any)
	events := out["events"].([]any)
	if len(events) != 1 || out["filtered"] != 1 {
		t.Fatalf("events = %d filtered = %v", len(events), out["filtered"])
	}
	payload := events[0].(map[string]any)["payload"].(map[string]any)
	if payload["subject"] != "Hello" || payload["messageTimestamp"] != "2026-01-01T00:00:00.000Z" {
		t.Fatalf("payload = %+v", payload)
	}
	if out["checkpoint"].(map[string]any)["historyId"] != "110" {
		t.Fatalf("checkpoint = %+v", out["checkpoint"])
	}

	if _, err := call(map[string]any{"historyId": "expired"}); err == nil || !triggerPollIsPermanent(err) {
		t.Fatalf("expired history err = %v", err)
	}
	if _, err := call(map[string]any{}); err == nil || !triggerPollIsPermanent(err) {
		t.Fatalf("invalid checkpoint err = %v", err)
	}
	if _, err := call(map[string]any{"historyId": "100", "messageOffset": 5}); err == nil || !triggerPollIsPermanent(err) {
		t.Fatalf("out of range offset err = %v", err)
	}
	if timestamp := gmailTimestamp("1767225600123", ""); timestamp != "2026-01-01T00:00:00.123Z" {
		t.Fatalf("timestamp = %s", timestamp)
	}
	var searchQ string
	searchExecutor := gmailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		searchQ = r.URL.Query().Get("q")
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"messages":[{"id":"m1"}]}`))
	})
	message := map[string]any{
		"id": "m1",
		"payload": map[string]any{"headers": []any{
			map[string]any{"name": "Message-ID", "value": "<id(1)@example.com>"},
		}},
	}
	matched, err := searchExecutor.matchesQuery(ctx, contract.TriggerExecuteRequest{Credentials: credentials}, "m1", message, "from:a@example.com", false)
	if err != nil || !matched {
		t.Fatalf("matchesQuery = %v err=%v", matched, err)
	}
	if searchQ != `from:a@example.com rfc822msgid:"id(1)@example.com"` {
		t.Fatalf("search q = %q", searchQ)
	}
	if _, err := executor.Execute(ctx, contract.TriggerExecuteRequest{
		TriggerID: "gmail.on_message_received", Operation: models.TriggerRead,
		Credentials: `{"accessToken":"wrong"}`, Input: map[string]any{"config": config},
	}); err == nil || !triggerPollIsConnection(err) {
		t.Fatalf("bad credentials err = %v", err)
	}
}
