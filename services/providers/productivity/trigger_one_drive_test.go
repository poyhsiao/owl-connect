package productivity

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"app/models"
	"app/services/contract"
)

func onedriveTriggerTestExecutor(t *testing.T, handler http.HandlerFunc) *OneDriveTriggerExecutor {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	executor := NewOneDriveTriggerExecutor()
	executor.baseURL = server.URL
	executor.client = server.Client()
	return executor
}

func onedriveTriggerTestConfig() map[string]any {
	return map[string]any{
		"events":          []any{"created", "updated", "deleted"},
		"itemId":          "",
		"itemTypes":       []any{"file", "folder"},
		"maxItemsPerPoll": float64(50),
		"parentFolderId":  "parent-1",
	}
}

func TestOneDriveTriggerSeedPollAndFailures(t *testing.T) {
	ctx := context.Background()
	credentials := `{"accessToken":"od-token"}`
	config := onedriveTriggerTestConfig()
	now := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	var top string

	executor := onedriveTriggerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		if r.Header.Get("authorization") != "Bearer od-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		q := r.URL.Query()
		switch {
		case r.URL.Path == "/me/drive/items/parent-1":
			_, _ = w.Write([]byte(`{"id":"parent-1"}`))
		case r.URL.Path == "/me/drive/items/missing":
			w.WriteHeader(http.StatusNotFound)
		case r.URL.Path == "/me/drive/items/parent-1/delta" && q.Get("token") == "latest":
			_, _ = w.Write([]byte(`{"@odata.deltaLink":"https://graph.microsoft.com/v1.0/me/drive/items/parent-1/delta?token=tok1","value":[]}`))
		case r.URL.Path == "/me/drive/items/parent-1/delta" && q.Get("token") == "expired":
			w.WriteHeader(http.StatusGone)
		case r.URL.Path == "/me/drive/items/parent-1/delta" && q.Get("token") == "tok1":
			top = q.Get("$top")
			_, _ = w.Write([]byte(`{"@odata.deltaLink":"https://graph.microsoft.com/v1.0/me/drive/items/parent-1/delta?token=tok2","value":[{"id":"f1","createdDateTime":"2026-01-03T00:00:00Z","eTag":"etag1","file":{"mimeType":"text/plain"},"name":"a.txt","parentReference":{"driveId":"d1","id":"parent-1"},"size":12,"webUrl":"https://example.com/a"},{"id":"f2","createdDateTime":"2026-01-01T00:00:00Z","eTag":"etag2","file":{},"name":"b.txt","parentReference":{"id":"other"}},{"id":"f3","deleted":{},"name":"gone.txt","parentReference":{"id":"parent-1"}},{"id":"f4","deleted":{},"name":"gone2.txt"},{"id":"root","root":{},"name":"root"}]}`))
		case r.URL.Path == "/me/drive/items/parent-1/delta" && q.Get("token") == "tok2":
			_, _ = w.Write([]byte(`{"@odata.nextLink":"https://graph.microsoft.com/v1.0/me/drive/items/parent-1/delta?token=page2","value":[{"id":"f1","createdDateTime":"2026-01-03T00:00:00Z","eTag":"etag9","file":{},"name":"a.txt","parentReference":{"id":"parent-1"}}]}`))
		default:
			http.NotFound(w, r)
		}
	})
	call := func(cfg map[string]any, checkpoint any) (any, error) {
		return executor.Execute(ctx, contract.TriggerExecuteRequest{
			TriggerID: "one_drive.on_item_changed", Operation: models.TriggerRead, Now: now,
			Credentials: credentials, Input: map[string]any{"config": cfg, "checkpoint": checkpoint},
		})
	}

	seed, err := call(config, nil)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	seedOut := seed.(map[string]any)
	seedCP := seedOut["checkpoint"].(map[string]any)
	if seedCP["deltaToken"] != "tok1" || seedCP["lastPolledAt"] != "2026-01-02T00:00:00.000Z" || seedCP["scope"] != "folder:parent-1" {
		t.Fatalf("seed checkpoint = %+v", seedCP)
	}
	if len(seedOut["events"].([]any)) != 0 {
		t.Fatalf("seed events = %+v", seedOut["events"])
	}

	// A persisted drive-scoped checkpoint (no scope) cannot continue on the
	// folder-scoped feed; read reseeds instead of failing permanently.
	legacy, err := call(config, map[string]any{
		"deltaToken": "drive-token", "lastPolledAt": "2026-01-02T00:00:00.000Z",
	})
	if err != nil {
		t.Fatalf("legacy checkpoint: %v", err)
	}
	legacyOut := legacy.(map[string]any)
	legacyCP := legacyOut["checkpoint"].(map[string]any)
	if legacyCP["deltaToken"] != "tok1" || legacyCP["scope"] != "folder:parent-1" || len(legacyOut["events"].([]any)) != 0 {
		t.Fatalf("legacy reseed = %+v", legacyOut)
	}

	now = time.Date(2026, 1, 4, 12, 0, 0, 0, time.UTC)
	read, err := call(config, seedCP)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	out := read.(map[string]any)
	events := out["events"].([]any)
	if len(events) != 3 || out["filtered"] != 1 {
		t.Fatalf("events = %d filtered = %v (%+v)", len(events), out["filtered"], out)
	}
	if top != "50" {
		t.Fatalf("$top = %q", top)
	}
	deletedDigest := sha256.Sum256([]byte(`["one-drive-deleted","tok1","f3"]`))
	wantDeletedKey := fmt.Sprintf("sha256:%s", hex.EncodeToString(deletedDigest[:]))
	if events[0].(map[string]any)["dedupeKey"] != "f1:etag1" || events[1].(map[string]any)["dedupeKey"] != wantDeletedKey {
		t.Fatalf("dedupeKeys = %v, %v", events[0].(map[string]any)["dedupeKey"], events[1].(map[string]any)["dedupeKey"])
	}
	payload := events[0].(map[string]any)["payload"].(map[string]any)
	if payload["changeType"] != "created" || payload["itemType"] != "file" || payload["mimeType"] != "text/plain" || payload["driveId"] != "d1" || payload["parentFolderId"] != "parent-1" || payload["name"] != "a.txt" {
		t.Fatalf("payload = %+v", payload)
	}
	deletedPayload := events[1].(map[string]any)["payload"].(map[string]any)
	if deletedPayload["changeType"] != "deleted" || deletedPayload["itemType"] != "file" || deletedPayload["eTag"] != nil {
		t.Fatalf("deleted payload = %+v", deletedPayload)
	}
	// A tombstone without parentReference from the folder-scoped feed must
	// not be dropped while the checkpoint advances past it.
	parentlessPayload := events[2].(map[string]any)["payload"].(map[string]any)
	if parentlessPayload["changeType"] != "deleted" || parentlessPayload["itemId"] != "f4" {
		t.Fatalf("parentless tombstone payload = %+v", parentlessPayload)
	}
	cp := out["checkpoint"].(map[string]any)
	if cp["deltaToken"] != "tok2" {
		t.Fatalf("checkpoint = %+v", cp)
	}

	paged, err := call(config, cp)
	if err != nil {
		t.Fatalf("paged: %v", err)
	}
	pagedOut := paged.(map[string]any)
	pagedCP := pagedOut["checkpoint"].(map[string]any)
	if pagedCP["deltaToken"] != "tok2" || pagedCP["pageToken"] != "page2" || pagedOut["hasMore"] != true {
		t.Fatalf("paged = %+v", pagedOut)
	}
	if got := pagedOut["events"].([]any); len(got) != 1 || got[0].(map[string]any)["payload"].(map[string]any)["changeType"] != "updated" {
		t.Fatalf("paged events = %+v", got)
	}

	if _, err := call(config, map[string]any{}); err == nil || !triggerPollIsPermanent(err) {
		t.Fatalf("invalid checkpoint err = %v", err)
	}
	if _, err := call(config, map[string]any{"deltaToken": "expired", "lastPolledAt": "2026-01-02T00:00:00.000Z", "scope": "folder:parent-1"}); err == nil || !triggerPollIsPermanent(err) {
		t.Fatalf("expired token err = %v", err)
	}
	badItemConfig := onedriveTriggerTestConfig()
	badItemConfig["itemId"] = "missing"
	if _, err := call(badItemConfig, nil); err == nil || !triggerPollIsPermanent(err) {
		t.Fatalf("missing item seed err = %v", err)
	}
	if _, err := executor.Execute(ctx, contract.TriggerExecuteRequest{
		TriggerID: "one_drive.on_item_changed", Operation: models.TriggerRead, Now: now,
		Credentials: `{"accessToken":"wrong"}`, Input: map[string]any{"config": config},
	}); err == nil || !triggerPollIsConnection(err) {
		t.Fatalf("bad credentials err = %v", err)
	}
}

func TestOneDriveTriggerParseTokenForms(t *testing.T) {
	cases := []struct {
		link string
		want string
		ok   bool
	}{
		{"https://graph.microsoft.com/v1.0/me/drive/root/delta(token=1230919asd190410jlka)", "1230919asd190410jlka", true},
		{"https://graph.microsoft.com/v1.0/me/drive/root/delta?(token='MzslMjM0')", "MzslMjM0", true},
		{"https://graph.microsoft.com/v1.0/me/drive/root/delta?token=tok1", "tok1", true},
		{"https://graph.microsoft.com/v1.0/me/drive/root/delta", "", false},
	}
	for _, tc := range cases {
		got, ok := oneDriveTriggerParseToken(tc.link)
		if ok != tc.ok || got != tc.want {
			t.Errorf("parseToken(%q) = %q, %v; want %q, %v", tc.link, got, ok, tc.want, tc.ok)
		}
	}
}
