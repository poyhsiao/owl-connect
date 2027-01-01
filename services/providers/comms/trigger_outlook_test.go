package comms

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
)

func outlookTriggerTestExecutor(t *testing.T, handler http.HandlerFunc) *OutlookTriggerExecutor {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	executor := NewOutlookTriggerExecutor()
	executor.baseURL = server.URL
	executor.client = server.Client()
	return executor
}

func outlookTriggerTestConfig() map[string]any {
	return map[string]any{
		"folder":              "inbox",
		"includeDrafts":       false,
		"maxMessagesPerPoll":  float64(25),
		"readStatus":          "All",
		"senderAddress":       "",
		"subjectContains":     "invoice",
		"withAttachmentsOnly": false,
	}
}

func TestOutlookTriggerSeedPollAndFailures(t *testing.T) {
	ctx := context.Background()
	credentials := `{"accessToken":"ol-token"}`
	config := outlookTriggerTestConfig()
	var markerTop, listFilter, listTop string

	executor := outlookTriggerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		if r.Header.Get("authorization") != "Bearer ol-token" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"code":"InvalidAuthenticationToken"}}`))
			return
		}
		if r.Header.Get("prefer") != `IdType="ImmutableId"` {
			t.Errorf("prefer header = %q", r.Header.Get("prefer"))
		}
		if r.URL.Path != "/me/mailFolders/inbox/messages" {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		if q.Get("$select") == "id,receivedDateTime" {
			markerTop = q.Get("$top")
			_, _ = w.Write([]byte(`{"value":[{"id":"seeded boundary must stay hidden","receivedDateTime":"2026-01-01T00:00:00Z"},{"id":"m-old","receivedDateTime":"2026-01-01T00:00:00Z"}]}`))
			return
		}
		if strings.HasPrefix(q.Get("$filter"), "receivedDateTime ge 1970-01-01T00:00:00Z") {
			_, _ = w.Write([]byte(`{"value":[{"id":"m-old","receivedDateTime":"2026-01-01T00:00:00Z"}]}`))
			return
		}
		listFilter = q.Get("$filter")
		listTop = q.Get("$top")
		switch {
		case strings.Contains(listFilter, "2026-01-01T00:00:00Z"):
			_, _ = w.Write([]byte(`{"value":[{"id":"m1","receivedDateTime":"2026-01-01T00:00:05Z","subject":"Your invoice","from":{"emailAddress":{"address":"a@example.com","name":"Ann"}},"toRecipients":[{"emailAddress":{"address":"b@example.com"}},{"emailAddress":{}}],"hasAttachments":true,"isRead":false,"importance":"normal","categories":["work"],"parentFolderId":"inbox","webLink":"https://example.com/m1","internetMessageId":"<m1@example.com>","conversationId":"conv1","bodyPreview":"preview"},{"id":"m2","receivedDateTime":"2026-01-01T00:00:05Z","subject":"Newsletter","isDraft":true},{"id":"m3","receivedDateTime":"2026-01-01T00:00:09Z","subject":"Invoice #42","isRead":true}]}`))
		case strings.Contains(listFilter, "2026-01-01T00:00:09Z"):
			_, _ = w.Write([]byte(`{"value":[{"id":"m3","receivedDateTime":"2026-01-01T00:00:09Z","subject":"Invoice #42"}]}`))
		default:
			_, _ = w.Write([]byte(`{"value":[]}`))
		}
	})
	call := func(checkpoint any) (any, error) {
		return executor.Execute(ctx, contract.TriggerExecuteRequest{
			TriggerID: "outlook.on_message_received", Operation: models.TriggerRead,
			Credentials: credentials, Input: map[string]any{"config": config, "checkpoint": checkpoint},
		})
	}

	seed, err := call(nil)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	seedOut := seed.(map[string]any)
	seedCP := seedOut["checkpoint"].(map[string]any)
	if seedCP["lastReceivedDateTime"] != "2026-01-01T00:00:00Z" {
		t.Fatalf("seed checkpoint = %+v", seedCP)
	}
	boundary, _ := seedCP["boundaryMessageIds"].([]any)
	if len(boundary) != 2 {
		t.Fatalf("seed boundary = %+v", boundary)
	}
	if markerTop != "100" {
		t.Fatalf("marker $top = %q", markerTop)
	}
	if len(seedOut["events"].([]any)) != 0 {
		t.Fatalf("seed events = %+v", seedOut["events"])
	}

	read, err := call(seedCP)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	out := read.(map[string]any)
	events := out["events"].([]any)
	if len(events) != 2 || out["filtered"] != 1 {
		t.Fatalf("events = %d filtered = %v (%+v)", len(events), out["filtered"], out)
	}
	payload := events[0].(map[string]any)["payload"].(map[string]any)
	if payload["messageId"] != "m1" || payload["from"] != "a@example.com" || payload["fromName"] != "Ann" {
		t.Fatalf("payload = %+v", payload)
	}
	toList, _ := payload["to"].([]any)
	if len(toList) != 1 || toList[0] != "b@example.com" {
		t.Fatalf("to = %+v", payload["to"])
	}
	if payload["subject"] != "Your invoice" || payload["receivedDateTime"] != "2026-01-01T00:00:05Z" {
		t.Fatalf("payload = %+v", payload)
	}
	cp := out["checkpoint"].(map[string]any)
	if cp["lastReceivedDateTime"] != "2026-01-01T00:00:09Z" {
		t.Fatalf("checkpoint = %+v", cp)
	}
	boundary, _ = cp["boundaryMessageIds"].([]any)
	if len(boundary) != 1 || boundary[0] != "m3" {
		t.Fatalf("boundary = %+v", boundary)
	}
	if listTop != "25" || !strings.Contains(listFilter, "receivedDateTime ge 2026-01-01T00:00:00Z") {
		t.Fatalf("list query filter=%q top=%q", listFilter, listTop)
	}

	// Same watermark again: the boundary message is deduplicated, no events.
	again, err := call(cp)
	if err != nil {
		t.Fatalf("again: %v", err)
	}
	if got := again.(map[string]any)["events"].([]any); len(got) != 0 {
		t.Fatalf("again events = %+v", got)
	}

	if _, err := call(map[string]any{"lastReceivedDateTime": "not-a-date"}); err == nil || !pollIsPermanent(err) {
		t.Fatalf("bad checkpoint err = %v", err)
	}
	if _, err := executor.Execute(ctx, contract.TriggerExecuteRequest{
		TriggerID: "outlook.on_message_received", Operation: models.TriggerRead,
		Credentials: `{"accessToken":"wrong"}`, Input: map[string]any{"config": config},
	}); err == nil || !pollIsConnection(err) {
		t.Fatalf("bad credentials err = %v", err)
	}
}
