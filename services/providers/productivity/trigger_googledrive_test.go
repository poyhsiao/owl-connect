package productivity

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"app/models"
	"app/services/contract"
)

func googleDriveTestChannelToken(secret, channelID string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("google-drive-channel/v1/" + channelID))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func TestGoogleDriveTriggersReconcileReceiveAndRead(t *testing.T) {
	now := time.Now().UTC()
	expirationMs := now.Add(7 * 24 * time.Hour).UnixMilli()
	var watchBody map[string]any
	var watchQuery string
	watchCalls := 0
	stopCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer gd-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/changes/startPageToken":
			_, _ = w.Write([]byte(`{"startPageToken":"page_1"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/changes/watch":
			watchCalls++
			watchQuery = r.URL.RawQuery
			watchBody = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&watchBody)
			_ = json.NewEncoder(w).Encode(map[string]any{"resourceId": "res_1", "expiration": fmt.Sprint(expirationMs)})
		case r.Method == http.MethodPost && r.URL.Path == "/channels/stop":
			stopCalls++
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/changes":
			switch r.URL.Query().Get("pageToken") {
			case "page_1":
				_, _ = w.Write([]byte(`{"changes":[{"kind":"drive#change","fileId":"f1","changeType":"created","time":"2026-01-02T00:00:00Z","driveId":"d1","file":{"id":"f1","name":"a.txt"}}],"newStartPageToken":"page_2"}`))
			case "page_2":
				_, _ = w.Write([]byte(`{"changes":[],"newStartPageToken":"page_3"}`))
			case "page_null":
				_, _ = w.Write([]byte(`{"changes":[],"nextPageToken":null,"newStartPageToken":"page_9"}`))
			default:
				w.WriteHeader(http.StatusBadRequest)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	executor := NewGoogledriveTriggerExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	ctx := tallyTriggerTestContext(t)
	config := map[string]any{
		"includeCorpusRemovals": false, "includeItemsFromAllDrives": true,
		"includeRemoved": true, "pageSize": float64(100), "restrictToMyDrive": false,
	}

	newState := func() (*contract.TriggerState, *map[string]any, *any) {
		subscription := map[string]any{}
		var checkpoint any
		state := &contract.TriggerState{
			Subscription: subscription,
			SaveSubscription: func(value map[string]any, _ time.Time) error {
				subscription = value
				return nil
			},
			SaveCheckpoint: func(value any) error {
				checkpoint = value
				return nil
			},
		}
		// Mirror the runtime state closures: persisted values update the
		// snapshot seen by later operations in the same call.
		inner := state.SaveSubscription
		state.SaveSubscription = func(value map[string]any, at time.Time) error {
			state.Subscription = value
			return inner(value, at)
		}
		innerCheckpoint := state.SaveCheckpoint
		state.SaveCheckpoint = func(value any) error {
			state.Checkpoint = value
			return innerCheckpoint(value)
		}
		return state, &subscription, &checkpoint
	}
	reconcile := func(triggerID string, state *contract.TriggerState, active bool) (any, error) {
		return executor.Execute(ctx, contract.TriggerExecuteRequest{
			TriggerID: triggerID, Operation: models.TriggerReconcile, Now: now,
			Credentials: `{"accessToken":"gd-token"}`,
			Input: map[string]any{
				"config":         config,
				"endpointUrl":    "https://flow.example/hook",
				"callbackSecret": "cb-secret",
				"active":         active,
			},
			State: state,
		})
	}

	state, subscriptionPtr, checkpointPtr := newState()
	out, err := reconcile("googledrive.changes_detected", state, true)
	if err != nil || out.(map[string]any)["outcome"] != "ready" {
		t.Fatalf("reconcile = %+v err=%v", out, err)
	}
	channels, _ := (*subscriptionPtr)["channels"].([]any)
	if len(channels) != 1 {
		t.Fatalf("subscription = %+v", *subscriptionPtr)
	}
	channel, _ := channels[0].(map[string]any)
	if channel["state"] != "active" || channel["resourceId"] != "res_1" {
		t.Fatalf("channel = %+v", channel)
	}
	channelID, _ := channel["id"].(string)
	if watchBody["address"] != "https://flow.example/hook" || watchBody["id"] != channelID || watchBody["type"] != "web_hook" {
		t.Fatalf("watchBody = %+v channelID=%s", watchBody, channelID)
	}
	if watchBody["token"] != googleDriveTestChannelToken("cb-secret", channelID) {
		t.Fatalf("watch token = %+v", watchBody["token"])
	}
	if checkpoint, ok := (*checkpointPtr).(map[string]any); !ok || checkpoint["pageToken"] != "page_1" {
		t.Fatalf("checkpoint = %+v", *checkpointPtr)
	}
	// A second reconcile adopts the still-valid channel without watching again.
	out, err = reconcile("googledrive.changes_detected", state, true)
	if err != nil || out.(map[string]any)["outcome"] != "ready" || watchCalls != 1 {
		t.Fatalf("second reconcile = %+v err=%v watchCalls=%d", out, err, watchCalls)
	}

	headersFor := func(id, token string) map[string]string {
		return map[string]string{
			"x-goog-channel-id":     id,
			"x-goog-resource-id":    "res_1",
			"x-goog-resource-state": "change",
			"x-goog-channel-token":  token,
			"x-goog-changed":        "file,drive",
			"x-goog-message-number": "42",
			"x-goog-resource-uri":   "https://www.googleapis.com/drive/v3/changes",
		}
	}
	headers := func(token string) map[string]string { return headersFor(channelID, token) }
	receive := func(token string) (any, error) {
		return executor.Execute(ctx, contract.TriggerExecuteRequest{
			TriggerID: "googledrive.changes_detected", Operation: models.TriggerReceive, Now: now,
			Credentials: `{"accessToken":"gd-token"}`,
			Input: map[string]any{
				"config":         config,
				"callbackSecret": "cb-secret",
				"headers":        headers(token),
				"rawBody":        "",
			},
			State: state,
		})
	}
	valid, err := receive(googleDriveTestChannelToken("cb-secret", channelID))
	if err != nil {
		t.Fatalf("receive err = %v", err)
	}
	result := valid.(map[string]any)
	if result["outcome"] != "event" || result["dedupeKey"] != "my-drive:page_1" || result["continue"] != false {
		t.Fatalf("receive = %+v", result)
	}
	eventsOut, _ := result["outputs"].(map[string]any)["events"].([]any)
	if len(eventsOut) != 1 {
		t.Fatalf("events = %+v", result["outputs"])
	}
	event := eventsOut[0].(map[string]any)
	if event["changeId"] != "d1:f1:2026-01-02T00:00:00Z:created:present" || event["fileId"] != "f1" || event["removed"] != false {
		t.Fatalf("event = %+v", event)
	}
	notification, _ := event["notification"].(map[string]any)
	changedTypes, _ := notification["changedTypes"].([]string)
	if len(changedTypes) != 2 || changedTypes[0] != "file" || notification["messageNumber"] != "42" || notification["resourceState"] != "change" {
		t.Fatalf("notification = %+v", notification)
	}
	if checkpoint, ok := (*checkpointPtr).(map[string]any); !ok || checkpoint["pageToken"] != "page_2" {
		t.Fatalf("checkpoint after receive = %+v", *checkpointPtr)
	}
	badToken, err := receive("bogus")
	if err != nil || badToken.(map[string]any)["status"] != http.StatusNotFound {
		t.Fatalf("bad token = %+v err=%v", badToken, err)
	}
	ignored, err := receive(googleDriveTestChannelToken("cb-secret", channelID))
	if err != nil || ignored.(map[string]any)["outcome"] != "ignored" {
		t.Fatalf("empty page = %+v err=%v", ignored, err)
	}

	// watch_changes: receive only wakes, read scans the same change stream.
	watchState, _, watchCheckpointPtr := newState()
	out, err = reconcile("googledrive.watch_changes", watchState, true)
	if err != nil || out.(map[string]any)["outcome"] != "ready" {
		t.Fatalf("watch reconcile = %+v err=%v", out, err)
	}
	watchChannels, _ := watchState.Subscription["channels"].([]any)
	watchChannel, _ := watchChannels[0].(map[string]any)
	watchChannelID, _ := watchChannel["id"].(string)
	wake, err := executor.Execute(ctx, contract.TriggerExecuteRequest{
		TriggerID: "googledrive.watch_changes", Operation: models.TriggerReceive, Now: now,
		Credentials: `{"accessToken":"gd-token"}`,
		Input: map[string]any{
			"config":         config,
			"callbackSecret": "cb-secret",
			"headers":        headersFor(watchChannelID, googleDriveTestChannelToken("cb-secret", watchChannelID)),
			"rawBody":        "",
		},
		State: watchState,
	})
	if err != nil || wake.(map[string]any)["outcome"] != "wake" {
		t.Fatalf("wake = %+v err=%v", wake, err)
	}
	_ = watchCheckpointPtr
	read, err := executor.Execute(ctx, contract.TriggerExecuteRequest{
		TriggerID: "googledrive.watch_changes", Operation: models.TriggerRead, Now: now,
		Credentials: `{"accessToken":"gd-token"}`,
		Input: map[string]any{
			"config":     config,
			"checkpoint": map[string]any{"pageToken": "page_1"},
		},
	})
	if err != nil {
		t.Fatalf("read err = %v", err)
	}
	readResult := read.(map[string]any)
	if readResult["dedupeKey"] != "my-drive:page_1" || readResult["hasMore"] != false {
		t.Fatalf("read = %+v", readResult)
	}
	readEvents, _ := readResult["outputs"].(map[string]any)["events"].([]any)
	if len(readEvents) != 1 || readEvents[0].(map[string]any)["fileId"] != "f1" {
		t.Fatalf("read events = %+v", readResult["outputs"])
	}
	// Background polling passes the persisted checkpoint JSON as cursor.
	cursorRead, err := executor.Execute(ctx, contract.TriggerExecuteRequest{
		TriggerID: "googledrive.watch_changes", Operation: models.TriggerRead, Now: now,
		Credentials: `{"accessToken":"gd-token"}`,
		Input:       map[string]any{"config": config, "cursor": `{"pageToken":"page_1"}`},
	})
	if err != nil {
		t.Fatalf("cursor read err = %v", err)
	}
	if cursorRead.(map[string]any)["dedupeKey"] != "my-drive:page_1" {
		t.Fatalf("cursor read = %+v", cursorRead)
	}
	if _, err := executor.Execute(ctx, contract.TriggerExecuteRequest{
		TriggerID: "googledrive.watch_changes", Operation: models.TriggerRead, Now: now,
		Credentials: `{"accessToken":"gd-token"}`,
		Input:       map[string]any{"config": config},
	}); err == nil {
		t.Fatal("expected permanent error for missing read checkpoint")
	}
	if _, err := executor.Execute(ctx, contract.TriggerExecuteRequest{
		TriggerID: "googledrive.watch_changes", Operation: models.TriggerRead, Now: now,
		Credentials: `{"accessToken":"gd-token"}`,
		Input:       map[string]any{"config": config, "checkpoint": map[string]any{"pageToken": "page_null"}},
	}); err == nil {
		t.Fatal("expected transient error for null nextPageToken")
	}

	out, err = reconcile("googledrive.changes_detected", state, false)
	if err != nil || out.(map[string]any)["outcome"] != "ready" || stopCalls == 0 {
		t.Fatalf("deactivate = %+v err=%v stopCalls=%d", out, err, stopCalls)
	}
	_ = watchQuery
}

func TestGoogleDriveFileChangeSeedPollAndFailures(t *testing.T) {
	now := time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)
	credentials := `{"accessToken":"gd-token"}`
	config := map[string]any{
		"changeType": "created", "driveId": "", "folderId": "folder123",
		"itemTypes": []any{"file"}, "maxFilesPerPoll": float64(50),
		"mimeTypes": []any{}, "namePrefix": "",
	}
	var listQueries []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer gd-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		q := r.URL.Query()
		switch {
		case r.URL.Path == "/files/folder123":
			if q.Get("supportsAllDrives") != "true" {
				t.Errorf("seed supportsAllDrives = %q", q.Get("supportsAllDrives"))
			}
			_, _ = w.Write([]byte(`{"id":"folder123","name":"F","mimeType":"application/vnd.google-apps.folder","trashed":false}`))
		case r.URL.Path == "/files/file999":
			_, _ = w.Write([]byte(`{"id":"file999","mimeType":"text/plain","trashed":false}`))
		case r.URL.Path == "/files/trash1":
			_, _ = w.Write([]byte(`{"id":"trash1","mimeType":"application/vnd.google-apps.folder","trashed":true}`))
		case r.URL.Path == "/files/ratelimited":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":{"errors":[{"reason":"rateLimitExceeded"}]}}`))
		case r.URL.Path == "/files":
			listQueries = append(listQueries, r.URL.RawQuery)
			switch q.Get("pageToken") {
			case "pt1":
				_, _ = w.Write([]byte(`{"nextPageToken":"pt2","files":[{"id":"f3","name":"c.txt","mimeType":"text/plain","createdTime":"2026-01-03T01:30:00Z","modifiedTime":"2026-01-03T01:30:00Z","parents":["folder123"]}]}`))
			case "pt-stale":
				t.Errorf("stale pageToken was sent: %s", r.URL.RawQuery)
				_, _ = w.Write([]byte(`{"files":[]}`))
			default:
				if q.Get("q") == "" {
					_, _ = w.Write([]byte(`{"files":[]}`))
					return
				}
				if strings.Contains(q.Get("q"), "createdTime >= '2026-01-03T00:59:00.000Z'") {
					// Only the older lookback-window file remains; the
					// watermark must not regress to its timestamp.
					_, _ = w.Write([]byte(`{"files":[{"id":"f2","name":"b.txt","mimeType":"text/plain","createdTime":"2026-01-03T00:30:00Z","modifiedTime":"2026-01-03T00:30:00Z","parents":["folder123"]}]}`))
					return
				}
				_, _ = w.Write([]byte(`{"files":[{"id":"f1","name":"a.txt","mimeType":"text/plain","createdTime":"2026-01-03T01:00:00Z","modifiedTime":"2026-01-03T02:00:00Z","parents":["folder123"],"webViewLink":"https://example.com/a","driveId":"d1","size":"12","lastModifyingUser":{"displayName":"Ann","emailAddress":"a@example.com"}},{"id":"f2","name":"b.txt","mimeType":"text/plain","createdTime":"2026-01-03T00:30:00Z","modifiedTime":"2026-01-03T00:30:00Z","parents":["folder123"]}]}`))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	executor := NewGoogledriveTriggerExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	call := func(cfg map[string]any, checkpoint any) (any, error) {
		return executor.Execute(context.Background(), contract.TriggerExecuteRequest{
			TriggerID: "googledrive.on_file_change", Operation: models.TriggerRead, Now: now,
			Credentials: credentials, Input: map[string]any{"config": cfg, "checkpoint": checkpoint},
		})
	}

	seed, err := call(config, nil)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	seedCP := seed.(map[string]any)["checkpoint"].(map[string]any)
	if seedCP["since"] != "2026-01-03T00:00:00.000Z" || seedCP["floor"] != "2026-01-03T00:00:00.000Z" || seedCP["changeType"] != "created" {
		t.Fatalf("seed checkpoint = %+v", seedCP)
	}
	if len(seed.(map[string]any)["events"].([]any)) != 0 {
		t.Fatalf("seed events = %+v", seed)
	}

	read, err := call(config, seedCP)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	out := read.(map[string]any)
	events := out["events"].([]any)
	if len(events) != 2 {
		t.Fatalf("events = %+v", out)
	}
	first := events[0].(map[string]any)["payload"].(map[string]any)
	if first["eventType"] != "file_created" || first["fileId"] != "f1" || first["size"] != "12" || first["itemType"] != "file" {
		t.Fatalf("payload = %+v", first)
	}
	if first["lastModifyingUser"].(map[string]any)["emailAddress"] != "a@example.com" {
		t.Fatalf("lastModifyingUser = %+v", first["lastModifyingUser"])
	}
	if _, hasSize := events[1].(map[string]any)["payload"].(map[string]any)["size"]; hasSize {
		t.Fatalf("second payload should omit size: %+v", events[1])
	}
	if events[0].(map[string]any)["dedupeKey"] != "f1:2026-01-03T01:00:00Z" {
		t.Fatalf("dedupeKey = %+v", events[0])
	}
	cp := out["checkpoint"].(map[string]any)
	if cp["since"] != "2026-01-03T01:00:00Z" {
		t.Fatalf("checkpoint = %+v", cp)
	}
	boundary, _ := cp["boundaryKeys"].([]any)
	if len(boundary) != 1 || boundary[0] != "f1:2026-01-03T01:00:00Z" {
		t.Fatalf("boundaryKeys = %+v", boundary)
	}
	if _, hasFloor := cp["floor"]; hasFloor {
		t.Fatalf("floor should be dropped once the window passes it: %+v", cp)
	}
	wantQuery := "'folder123' in parents and trashed = false and createdTime >= '2026-01-03T00:00:00.000Z' and mimeType != 'application/vnd.google-apps.folder'"
	foundQuery := false
	for _, raw := range listQueries {
		values, _ := url.ParseQuery(raw)
		if values.Get("q") == wantQuery && values.Get("pageSize") == "50" && values.Get("corpora") == "allDrives" && values.Get("spaces") == "drive" {
			foundQuery = true
		}
	}
	if !foundQuery {
		t.Fatalf("queries = %v want q=%q", listQueries, wantQuery)
	}

	// A remaining older lookback file must not move the watermark backward.
	again, err := call(config, cp)
	if err != nil {
		t.Fatalf("again: %v", err)
	}
	if got := again.(map[string]any)["checkpoint"].(map[string]any)["since"]; got != "2026-01-03T01:00:00Z" {
		t.Fatalf("since regressed to %v", got)
	}

	// Paged continuation keeps the page token and maxSeen in the checkpoint.
	pagedCheckpoint := map[string]any{
		"changeType": "created", "since": "2026-01-03T01:00:00Z",
		"pageToken": "pt1", "pageQuery": "|" + "'folder123' in parents and trashed = false and createdTime >= '2026-01-03T00:59:00.000Z' and mimeType != 'application/vnd.google-apps.folder'",
		"maxSeen": "2026-01-03T01:00:00Z",
	}
	paged, err := call(config, pagedCheckpoint)
	if err != nil {
		t.Fatalf("paged: %v", err)
	}
	pagedOut := paged.(map[string]any)
	pagedCP := pagedOut["checkpoint"].(map[string]any)
	if pagedCP["pageToken"] != "pt2" || pagedCP["maxSeen"] != "2026-01-03T01:30:00Z" || pagedOut["hasMore"] != true {
		t.Fatalf("paged = %+v", pagedOut)
	}

	// A checkpoint whose recorded query no longer matches must not send
	// its stale page token.
	staleCheckpoint := map[string]any{
		"changeType": "created", "since": "2026-01-03T01:00:00Z",
		"pageToken": "pt-stale", "pageQuery": "stale",
	}
	if _, err := call(config, staleCheckpoint); err != nil {
		t.Fatalf("stale page: %v", err)
	}

	// A changeType flip reseeds instead of polling.
	reseeded, err := call(config, map[string]any{"changeType": "updated", "since": "2026-01-03T01:00:00Z"})
	if err != nil {
		t.Fatalf("reseeded: %v", err)
	}
	rsCP := reseeded.(map[string]any)["checkpoint"].(map[string]any)
	if rsCP["changeType"] != "created" || rsCP["since"] != "2026-01-03T00:00:00.000Z" {
		t.Fatalf("reseeded checkpoint = %+v", rsCP)
	}

	if _, err := call(config, map[string]any{"since": "bad"}); err == nil || !triggerPollIsPermanent(err) {
		t.Fatalf("invalid checkpoint err = %v", err)
	}
	notFolder := map[string]any{
		"changeType": "created", "driveId": "", "folderId": "file999",
		"itemTypes": []any{"file"}, "maxFilesPerPoll": float64(50), "mimeTypes": []any{}, "namePrefix": "",
	}
	if _, err := call(notFolder, nil); err == nil || !triggerPollIsPermanent(err) {
		t.Fatalf("not-a-folder seed err = %v", err)
	}
	trashed := map[string]any{
		"changeType": "created", "driveId": "", "folderId": "trash1",
		"itemTypes": []any{"file"}, "maxFilesPerPoll": float64(50), "mimeTypes": []any{}, "namePrefix": "",
	}
	if _, err := call(trashed, nil); err == nil || !triggerPollIsPermanent(err) {
		t.Fatalf("trashed seed err = %v", err)
	}
	rateLimited := map[string]any{
		"changeType": "created", "driveId": "", "folderId": "ratelimited",
		"itemTypes": []any{"file"}, "maxFilesPerPoll": float64(50), "mimeTypes": []any{}, "namePrefix": "",
	}
	if _, err := call(rateLimited, nil); err == nil || triggerPollIsPermanent(err) || triggerPollIsConnection(err) {
		t.Fatalf("rate limited seed err = %v, want transient", err)
	}
	if _, err := executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		TriggerID: "googledrive.on_file_change", Operation: models.TriggerRead, Now: now,
		Credentials: `{"accessToken":"wrong"}`, Input: map[string]any{"config": config},
	}); err == nil || !triggerPollIsConnection(err) {
		t.Fatalf("bad credentials err = %v", err)
	}
}
