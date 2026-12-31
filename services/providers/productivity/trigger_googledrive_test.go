package productivity

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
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
