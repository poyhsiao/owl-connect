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

func TestOutlookTriggerFullProcessedPage(t *testing.T) {
	ctx := context.Background()
	config := outlookTriggerTestConfig()
	config["maxMessagesPerPoll"] = float64(1)
	checkpoint := map[string]any{
		"boundaryMessageIds":   []any{"m1"},
		"lastReceivedDateTime": "2026-01-01T00:00:00Z",
	}
	call := func(executor *OutlookTriggerExecutor) (map[string]any, error) {
		out, err := executor.Execute(ctx, contract.TriggerExecuteRequest{
			TriggerID: "outlook.on_message_received", Operation: models.TriggerRead,
			Credentials: `{"accessToken":"ol-token"}`, Input: map[string]any{"config": config, "checkpoint": checkpoint},
		})
		if err != nil {
			return nil, err
		}
		return out.(map[string]any), nil
	}

	// Exhausted full page of processed boundary messages: empty success, not
	// a permanent stuck-cursor error.
	exhausted := outlookTriggerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"value":[{"id":"m1","receivedDateTime":"2026-01-01T00:00:00Z","subject":"Invoice"}]}`))
	})
	out, err := call(exhausted)
	if err != nil {
		t.Fatalf("exhausted full processed page: %v", err)
	}
	if got := out["events"].([]any); len(got) != 0 || out["hasMore"] == true {
		t.Fatalf("exhausted out = %+v", out)
	}
	if got := out["checkpoint"].(map[string]any)["lastReceivedDateTime"]; got != "2026-01-01T00:00:00Z" {
		t.Fatalf("exhausted checkpoint = %+v", out["checkpoint"])
	}

	// The same processed page with a continuation must reach the unread
	// message on the next page instead of failing or repeating page one.
	continued := outlookTriggerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		if r.URL.Query().Get("$skiptoken") == "skip1" {
			_, _ = w.Write([]byte(`{"value":[{"id":"m2","receivedDateTime":"2026-01-01T00:00:05Z","subject":"Invoice #2"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"@odata.nextLink":"https://graph.microsoft.com/v1.0/me/mailFolders/inbox/messages?$skiptoken=skip1","value":[{"id":"m1","receivedDateTime":"2026-01-01T00:00:00Z","subject":"Invoice"}]}`))
	})
	out, err = call(continued)
	if err != nil {
		t.Fatalf("continued full processed page: %v", err)
	}
	events := out["events"].([]any)
	if len(events) != 1 || events[0].(map[string]any)["payload"].(map[string]any)["messageId"] != "m2" {
		t.Fatalf("continued events = %+v", out)
	}
	cp := out["checkpoint"].(map[string]any)
	boundary, _ := cp["boundaryMessageIds"].([]any)
	if cp["lastReceivedDateTime"] != "2026-01-01T00:00:05Z" || len(boundary) != 1 || boundary[0] != "m2" {
		t.Fatalf("continued checkpoint = %+v", cp)
	}
}

func TestOutlookTriggerShortProcessedPageFollowsNextLink(t *testing.T) {
	ctx := context.Background()
	config := outlookTriggerTestConfig()
	checkpoint := map[string]any{
		"boundaryMessageIds":   []any{"m1"},
		"lastReceivedDateTime": "2026-01-01T00:00:00Z",
	}
	// Graph may return fewer rows than $top while still providing nextLink;
	// a processed boundary page must follow it instead of stopping early.
	executor := outlookTriggerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		if r.URL.Query().Get("$skiptoken") == "skip1" {
			_, _ = w.Write([]byte(`{"value":[{"id":"m2","receivedDateTime":"2026-01-01T00:00:05Z","subject":"Invoice #2"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"@odata.nextLink":"https://graph.microsoft.com/v1.0/me/mailFolders/inbox/messages?$skiptoken=skip1","value":[{"id":"m1","receivedDateTime":"2026-01-01T00:00:00Z","subject":"Invoice"}]}`))
	})
	out, err := executor.Execute(ctx, contract.TriggerExecuteRequest{
		TriggerID: "outlook.on_message_received", Operation: models.TriggerRead,
		Credentials: `{"accessToken":"ol-token"}`, Input: map[string]any{"config": config, "checkpoint": checkpoint},
	})
	if err != nil {
		t.Fatalf("short processed page: %v", err)
	}
	result := out.(map[string]any)
	events := result["events"].([]any)
	if len(events) != 1 || events[0].(map[string]any)["payload"].(map[string]any)["messageId"] != "m2" {
		t.Fatalf("short processed page events = %+v", result)
	}
}

func TestOutlookTriggerSkipContinuation(t *testing.T) {
	ctx := context.Background()
	config := outlookTriggerTestConfig()
	checkpoint := map[string]any{
		"boundaryMessageIds":   []any{"m1"},
		"lastReceivedDateTime": "2026-01-01T00:00:00Z",
	}
	// Graph may continue with $skip, and may emit an empty page with a next
	// link; the continuation query and empty pages must both be followed.
	executor := outlookTriggerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		if r.URL.Query().Get("$skip") == "1" {
			_, _ = w.Write([]byte(`{"value":[{"id":"m2","receivedDateTime":"2026-01-01T00:00:05Z","subject":"Invoice #2"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"@odata.nextLink":"https://graph.microsoft.com/v1.0/me/mailFolders/inbox/messages?$skip=1","value":[]}`))
	})
	out, err := executor.Execute(ctx, contract.TriggerExecuteRequest{
		TriggerID: "outlook.on_message_received", Operation: models.TriggerRead,
		Credentials: `{"accessToken":"ol-token"}`, Input: map[string]any{"config": config, "checkpoint": checkpoint},
	})
	if err != nil {
		t.Fatalf("skip continuation: %v", err)
	}
	result := out.(map[string]any)
	events := result["events"].([]any)
	if len(events) != 1 || events[0].(map[string]any)["payload"].(map[string]any)["messageId"] != "m2" {
		t.Fatalf("skip continuation events = %+v", result)
	}
}
