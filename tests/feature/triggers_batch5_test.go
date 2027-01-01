package feature_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"app/database/factories"
	"app/models"
	"app/tests"
)

// Notion poll trigger: seed resolves the data source, read emits added and
// updated page events, invalid checkpoint and rejected Connection fail.
func TestNotionOnDatabasePageEventTriggerRead(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	batch4Connection(t, client, ws, "notion", models.AuthOAuth2, "default", `{"accessToken":"nt-b5"}`)
	batch4Connection(t, client, ws, "notion", models.AuthOAuth2, "bad", `{"accessToken":"wrong"}`)
	_, plain := triggerToken(t, client, ws, []string{"notion.on_database_page_event"})

	databaseID := "12345678-1234-1234-1234-123456789abc"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer nt-b5" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		switch {
		case r.URL.Path == "/v1/databases/"+databaseID:
			_, _ = w.Write([]byte(`{"id":"db","data_sources":[{"id":"ds-1"}]}`))
		case r.URL.Path == "/v1/data_sources/ds-1/query":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["page_size"] == float64(1) {
				_, _ = w.Write([]byte(`{"results":[],"has_more":false}`))
				return
			}
			_, _ = w.Write([]byte(`{"has_more":false,"results":[{"id":"page-1","created_time":"2026-01-02T03:30:00.000Z","last_edited_time":"2026-01-02T03:30:00Z","url":"https://example.com/p1","properties":{"Name":{"type":"title","title":[{"plain_text":"B5"}]}}},{"id":"page-2","created_time":"2026-01-02T03:30:00Z","last_edited_time":"2026-01-02T04:00:00Z","properties":{}}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	routeDefaultClient(t, server)

	// Empty-string config fields are omitted, as in batch 4: the HTTP
	// binder normalizes them away and the catalog default ("") applies.
	config := map[string]any{
		"databaseId":        databaseID,
		"events":            []any{"page_added", "page_updated"},
		"includeProperties": true, "maxItemsPerPoll": float64(25),
	}
	seed := batch4Request(client, plain, "notion", "notion.on_database_page_event", map[string]any{
		"operation": "read", "config": config,
	})
	seed.AssertStatus(200)
	checkpoint := batch4Checkpoint(t, seed)
	if checkpoint["dataSourceId"] != "ds-1" || checkpoint["cursorField"] != "last_edited_time" {
		t.Fatalf("seed = %s", seed.Body)
	}
	read := batch4Request(client, plain, "notion", "notion.on_database_page_event", map[string]any{
		"operation": "read", "config": config, "checkpoint": checkpoint,
	})
	read.AssertStatus(200)
	if !strings.Contains(read.Body, `"pageId":"page-1"`) || !strings.Contains(read.Body, `"event":"page_updated"`) {
		t.Fatalf("read = %s", read.Body)
	}
	invalidCheckpoint := map[string]any{}
	for key, value := range checkpoint {
		invalidCheckpoint[key] = value
	}
	invalidCheckpoint["cursorField"] = "bogus"
	invalid := batch4Request(client, plain, "notion", "notion.on_database_page_event", map[string]any{
		"operation": "read", "config": config, "checkpoint": invalidCheckpoint,
	})
	invalid.AssertStatus(422)
	rejected := batch4Request(client, plain, "notion", "notion.on_database_page_event", map[string]any{
		"operation": "read", "config": config, "connection": "bad",
	})
	rejected.AssertStatus(409)
}

// OneDrive poll trigger: seed captures the delta token, read emits the
// created item, invalid checkpoint and rejected Connection fail.
func TestOneDriveOnItemChangedTriggerRead(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	batch4Connection(t, client, ws, "one_drive", models.AuthOAuth2, "default", `{"accessToken":"od-b5"}`)
	batch4Connection(t, client, ws, "one_drive", models.AuthOAuth2, "bad", `{"accessToken":"wrong"}`)
	_, plain := triggerToken(t, client, ws, []string{"one_drive.on_item_changed"})

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer od-b5" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		if r.URL.Path != "/v1.0/me/drive/root/delta" {
			http.NotFound(w, r)
			return
		}
		switch r.URL.Query().Get("token") {
		case "latest":
			_, _ = w.Write([]byte(`{"@odata.deltaLink":"https://graph.microsoft.com/v1.0/me/drive/root/delta?token=tok1","value":[]}`))
		case "tok1":
			_, _ = w.Write([]byte(`{"@odata.deltaLink":"https://graph.microsoft.com/v1.0/me/drive/root/delta?token=tok2","value":[{"id":"f1","createdDateTime":"2099-01-01T00:00:00Z","eTag":"etag1","file":{"mimeType":"text/plain"},"name":"a.txt","parentReference":{"driveId":"d1","id":"p1"},"size":12}]}`))
		default:
			_, _ = w.Write([]byte(`{"value":[]}`))
		}
	}))
	t.Cleanup(server.Close)
	routeDefaultClient(t, server)

	config := map[string]any{
		"events":    []any{"created", "updated", "deleted"},
		"itemTypes": []any{"file"}, "maxItemsPerPoll": float64(50),
	}
	seed := batch4Request(client, plain, "one_drive", "one_drive.on_item_changed", map[string]any{
		"operation": "read", "config": config,
	})
	seed.AssertStatus(200)
	checkpoint := batch4Checkpoint(t, seed)
	if checkpoint["deltaToken"] != "tok1" {
		t.Fatalf("seed = %s", seed.Body)
	}
	read := batch4Request(client, plain, "one_drive", "one_drive.on_item_changed", map[string]any{
		"operation": "read", "config": config, "checkpoint": checkpoint,
	})
	read.AssertStatus(200)
	if !strings.Contains(read.Body, `"itemId":"f1"`) || !strings.Contains(read.Body, `"changeType":"created"`) {
		t.Fatalf("read = %s", read.Body)
	}
	invalid := batch4Request(client, plain, "one_drive", "one_drive.on_item_changed", map[string]any{
		"operation": "read", "config": config, "checkpoint": map[string]any{},
	})
	invalid.AssertStatus(422)
	rejected := batch4Request(client, plain, "one_drive", "one_drive.on_item_changed", map[string]any{
		"operation": "read", "config": config, "connection": "bad",
	})
	rejected.AssertStatus(409)
}

// Outlook poll trigger: seed captures the boundary watermark, read emits
// the new message, invalid checkpoint and rejected Connection fail.
func TestOutlookOnMessageReceivedTriggerRead(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	batch4Connection(t, client, ws, "outlook", models.AuthOAuth2, "default", `{"accessToken":"ol-b5"}`)
	batch4Connection(t, client, ws, "outlook", models.AuthOAuth2, "bad", `{"accessToken":"wrong"}`)
	_, plain := triggerToken(t, client, ws, []string{"outlook.on_message_received"})

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("prefer") == "" {
			t.Errorf("missing Prefer header")
		}
		if r.Header.Get("authorization") != "Bearer ol-b5" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"code":"InvalidAuthenticationToken"}}`))
			return
		}
		w.Header().Set("content-type", "application/json")
		if r.URL.Path != "/v1.0/me/mailFolders/inbox/messages" {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		switch {
		case q.Get("$select") == "id,receivedDateTime":
			_, _ = w.Write([]byte(`{"value":[{"id":"m0","receivedDateTime":"2026-01-01T00:00:00Z"}]}`))
		case q.Get("$top") == "1":
			_, _ = w.Write([]byte(`{"value":[{"id":"m0","receivedDateTime":"2026-01-01T00:00:00Z"}]}`))
		default:
			_, _ = w.Write([]byte(`{"value":[{"id":"m1","receivedDateTime":"2026-01-02T00:00:00Z","subject":"B5 hello","from":{"emailAddress":{"address":"a@example.com","name":"Ann"}}}]}`))
		}
	}))
	t.Cleanup(server.Close)
	routeDefaultClient(t, server)

	config := map[string]any{
		"folder": "inbox", "includeDrafts": false,
		"maxMessagesPerPoll": float64(25), "readStatus": "All",
		"withAttachmentsOnly": false,
	}
	seed := batch4Request(client, plain, "outlook", "outlook.on_message_received", map[string]any{
		"operation": "read", "config": config,
	})
	seed.AssertStatus(200)
	checkpoint := batch4Checkpoint(t, seed)
	if checkpoint["lastReceivedDateTime"] != "2026-01-01T00:00:00Z" {
		t.Fatalf("seed = %s", seed.Body)
	}
	read := batch4Request(client, plain, "outlook", "outlook.on_message_received", map[string]any{
		"operation": "read", "config": config, "checkpoint": checkpoint,
	})
	read.AssertStatus(200)
	if !strings.Contains(read.Body, `"messageId":"m1"`) || !strings.Contains(read.Body, `"subject":"B5 hello"`) {
		t.Fatalf("read = %s", read.Body)
	}
	invalid := batch4Request(client, plain, "outlook", "outlook.on_message_received", map[string]any{
		"operation": "read", "config": config, "checkpoint": map[string]any{"lastReceivedDateTime": "bad"},
	})
	invalid.AssertStatus(422)
	rejected := batch4Request(client, plain, "outlook", "outlook.on_message_received", map[string]any{
		"operation": "read", "config": config, "connection": "bad",
	})
	rejected.AssertStatus(409)
}

// Slack poll trigger: seed captures the latest ts, read emits the new
// message, invalid checkpoint and rejected Connection fail.
func TestSlackOnMessagePostedTriggerRead(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	batch4Connection(t, client, ws, "slack", models.AuthOAuth2, "default", `{"accessToken":"sl-b5"}`)
	batch4Connection(t, client, ws, "slack", models.AuthOAuth2, "bad", `{"accessToken":"wrong"}`)
	_, plain := triggerToken(t, client, ws, []string{"slack.on_message_posted"})

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		if r.Header.Get("authorization") != "Bearer sl-b5" {
			_, _ = w.Write([]byte(`{"ok":false,"error":"invalid_auth"}`))
			return
		}
		if r.URL.Path != "/api/conversations.history" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("limit") == "1" {
			_, _ = w.Write([]byte(`{"ok":true,"messages":[{"ts":"1767225600.000100","user":"U1","text":"old"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"has_more":false,"messages":[{"ts":"1767225601.000001","user":"U1","text":"b5 hello"}]}`))
	}))
	t.Cleanup(server.Close)
	routeDefaultClient(t, server)

	config := map[string]any{
		"channelId":          "C0122KQ70S7E",
		"includeBotMessages": false, "includeSystemMessages": false,
		"maxMessagesPerPoll": float64(15),
	}
	seed := batch4Request(client, plain, "slack", "slack.on_message_posted", map[string]any{
		"operation": "read", "config": config,
	})
	seed.AssertStatus(200)
	checkpoint := batch4Checkpoint(t, seed)
	if checkpoint["lastTs"] != "1767225600.000100" {
		t.Fatalf("seed = %s", seed.Body)
	}
	read := batch4Request(client, plain, "slack", "slack.on_message_posted", map[string]any{
		"operation": "read", "config": config, "checkpoint": checkpoint,
	})
	read.AssertStatus(200)
	if !strings.Contains(read.Body, `"messageTs":"1767225601.000001"`) || !strings.Contains(read.Body, `"text":"b5 hello"`) {
		t.Fatalf("read = %s", read.Body)
	}
	invalid := batch4Request(client, plain, "slack", "slack.on_message_posted", map[string]any{
		"operation": "read", "config": config, "checkpoint": map[string]any{},
	})
	invalid.AssertStatus(422)
	rejected := batch4Request(client, plain, "slack", "slack.on_message_posted", map[string]any{
		"operation": "read", "config": config, "connection": "bad",
	})
	rejected.AssertStatus(409)
}

// Google Drive poll trigger: seed probes the folder, read emits the created
// file, invalid checkpoint and rejected Connection fail.
func TestGoogleDriveOnFileChangeTriggerRead(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	batch4Connection(t, client, ws, "googledrive", models.AuthOAuth2, "default", `{"accessToken":"gd-b5"}`)
	batch4Connection(t, client, ws, "googledrive", models.AuthOAuth2, "bad", `{"accessToken":"wrong"}`)
	_, plain := triggerToken(t, client, ws, []string{"googledrive.on_file_change"})

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer gd-b5" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		switch r.URL.Path {
		case "/drive/v3/files/folder123":
			_, _ = w.Write([]byte(`{"id":"folder123","name":"F","mimeType":"application/vnd.google-apps.folder","trashed":false}`))
		case "/drive/v3/files":
			_, _ = w.Write([]byte(`{"files":[{"id":"f1","name":"a.txt","mimeType":"text/plain","createdTime":"2026-01-03T01:00:00Z","modifiedTime":"2026-01-03T01:00:00Z","parents":["folder123"],"driveId":"d1"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	routeDefaultClient(t, server)

	config := map[string]any{
		"changeType": "created", "folderId": "folder123",
		"itemTypes": []any{"file"}, "maxFilesPerPoll": float64(50),
	}
	seed := batch4Request(client, plain, "googledrive", "googledrive.on_file_change", map[string]any{
		"operation": "read", "config": config,
	})
	seed.AssertStatus(200)
	checkpoint := batch4Checkpoint(t, seed)
	if checkpoint["changeType"] != "created" {
		t.Fatalf("seed = %s", seed.Body)
	}
	read := batch4Request(client, plain, "googledrive", "googledrive.on_file_change", map[string]any{
		"operation": "read", "config": config, "checkpoint": checkpoint,
	})
	read.AssertStatus(200)
	if !strings.Contains(read.Body, `"fileId":"f1"`) || !strings.Contains(read.Body, `"eventType":"file_created"`) {
		t.Fatalf("read = %s", read.Body)
	}
	invalid := batch4Request(client, plain, "googledrive", "googledrive.on_file_change", map[string]any{
		"operation": "read", "config": config, "checkpoint": map[string]any{"since": "bad"},
	})
	invalid.AssertStatus(422)
	rejected := batch4Request(client, plain, "googledrive", "googledrive.on_file_change", map[string]any{
		"operation": "read", "config": config, "connection": "bad",
	})
	rejected.AssertStatus(409)
}
