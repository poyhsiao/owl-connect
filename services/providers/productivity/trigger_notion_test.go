package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"app/models"
	"app/services/contract"
)

func notionTriggerTestExecutor(t *testing.T, handler http.HandlerFunc) *NotionTriggerExecutor {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	executor := NewNotionTriggerExecutor()
	executor.baseURL = server.URL
	executor.client = server.Client()
	return executor
}

func notionTriggerTestConfig() map[string]any {
	return map[string]any{
		"dataSourceId":      "",
		"databaseId":        "12345678-1234-1234-1234-123456789ABC",
		"events":            []any{"page_added", "page_updated"},
		"includeProperties": true,
		"maxItemsPerPoll":   float64(25),
	}
}

func TestNotionTriggerSeedPollAndFailures(t *testing.T) {
	ctx := context.Background()
	credentials := `{"accessToken":"nt-token"}`
	config := notionTriggerTestConfig()
	databasePath := "/databases/12345678-1234-1234-1234-123456789ABC"
	queryPath := "/data_sources/ds-1/query"
	target := "12345678-1234-1234-1234-123456789ABC|"
	var cursors []string
	var firstFilter map[string]any

	executor := notionTriggerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		if r.Header.Get("authorization") != "Bearer nt-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Header.Get("notion-version") != "2026-03-11" {
			t.Errorf("notion-version = %q", r.Header.Get("notion-version"))
		}
		switch {
		case r.URL.Path == databasePath && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"id":"db","data_sources":[{"id":"ds-1"}]}`))
		case strings.HasPrefix(r.URL.Path, "/databases/"):
			w.WriteHeader(http.StatusNotFound)
		case r.URL.Path == queryPath && r.Method == http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["page_size"] == float64(1) {
				_, _ = w.Write([]byte(`{"results":[],"has_more":false}`))
				return
			}
			cursor, _ := body["start_cursor"].(string)
			cursors = append(cursors, cursor)
			if firstFilter == nil {
				firstFilter, _ = body["filter"].(map[string]any)
			}
			filterText, _ := body["filter"].(map[string]any)
			since := ""
			if fieldFilter, ok := filterText["last_edited_time"].(map[string]any); ok {
				since, _ = fieldFilter["on_or_after"].(string)
				if since == "" {
					since, _ = fieldFilter["after"].(string)
				}
			}
			switch {
			case cursor == "cur-restart":
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"code":"validation_error"}`))
			case since == "2026-01-02T04:00:00Z" && cursor == "":
				_, _ = w.Write([]byte(`{"has_more":true,"next_cursor":"cur-restart","results":[{"id":"page-4","created_time":"2026-01-02T03:30:00Z","last_edited_time":"2026-01-02T05:00:00Z","properties":{}}]}`))
			case since == "2026-01-02T05:00:00Z" && cursor == "":
				_, _ = w.Write([]byte(`{"has_more":true,"next_cursor":"cur-trunc","request_status":{"type":"incomplete"},"results":[{"id":"page-5","created_time":"2026-01-02T05:30:00Z","last_edited_time":"2026-01-02T05:30:00Z","properties":{}}]}`))
			case cursor == "":
				_, _ = w.Write([]byte(`{"has_more":true,"next_cursor":"cur1","results":[{"id":"page-1","created_time":"2026-01-02T03:30:00.000Z","last_edited_time":"2026-01-02T03:30:00Z","url":"https://www.notion.so/page-1","created_by":{"id":"u1"},"last_edited_by":{"id":"u1"},"properties":{"Name":{"type":"title","title":[{"plain_text":"Hel"},{"plain_text":"lo"}]}}},{"id":"page-2","created_time":"2026-01-02T03:30:00Z","last_edited_time":"2026-01-02T03:45:00Z","properties":{"Ignored":{"type":"rich_text"}}}]}`))
			case cursor == "cur1":
				_, _ = w.Write([]byte(`{"has_more":false,"results":[{"id":"page-3","created_time":"2026-01-02T04:00:00Z","last_edited_time":"2026-01-02T04:00:00Z","properties":{}}]}`))
			default:
				_, _ = w.Write([]byte(`{"has_more":false,"results":[]}`))
			}
		default:
			http.NotFound(w, r)
		}
	})
	now := time.Date(2026, 1, 2, 3, 4, 30, 0, time.UTC)
	call := func(cfg map[string]any, checkpoint any) (any, error) {
		return executor.Execute(ctx, contract.TriggerExecuteRequest{
			TriggerID: "notion.on_database_page_event", Operation: models.TriggerRead, Now: now,
			Credentials: credentials, Input: map[string]any{"config": cfg, "checkpoint": checkpoint},
		})
	}

	seed, err := call(config, nil)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	seedOut := seed.(map[string]any)
	seedCP := seedOut["checkpoint"].(map[string]any)
	if seedCP["cursorField"] != "last_edited_time" || seedCP["dataSourceId"] != "ds-1" || seedCP["since"] != "2026-01-02T03:04:30.000Z" || seedCP["target"] != target {
		t.Fatalf("seed checkpoint = %+v", seedCP)
	}
	if len(seedOut["events"].([]any)) != 0 {
		t.Fatalf("seed events = %+v", seedOut["events"])
	}
	if firstFilter != nil {
		t.Fatalf("seed probe filter captured as drain filter")
	}

	read, err := call(config, seedCP)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	out := read.(map[string]any)
	events := out["events"].([]any)
	if len(events) != 3 || out["filtered"] != 0 {
		t.Fatalf("events = %d filtered = %v (%+v)", len(events), out["filtered"], out)
	}
	if len(cursors) != 2 || cursors[0] != "" || cursors[1] != "cur1" {
		t.Fatalf("cursors = %v", cursors)
	}
	first := events[0].(map[string]any)["payload"].(map[string]any)
	if first["event"] != "page_added" || first["title"] != "Hello" || first["databaseId"] != "12345678-1234-1234-1234-123456789abc" || first["pageId"] != "page-1" {
		t.Fatalf("first payload = %+v", first)
	}
	if events[0].(map[string]any)["dedupeKey"] != "added:page-1" {
		t.Fatalf("first dedupe = %+v", events[0])
	}
	second := events[1].(map[string]any)["payload"].(map[string]any)
	if second["event"] != "page_updated" || events[1].(map[string]any)["dedupeKey"] != "updated:page-2:2026-01-02T03:45:00.000Z" {
		t.Fatalf("second = %+v %+v", second, events[1])
	}
	third := events[2].(map[string]any)["payload"].(map[string]any)
	if third["createdBy"].(map[string]any)["id"] != "" || third["url"] != "" {
		t.Fatalf("third payload = %+v", third)
	}
	cp := out["checkpoint"].(map[string]any)
	if cp["since"] != "2026-01-02T04:00:00Z" || cp["startCursor"] != nil {
		t.Fatalf("checkpoint = %+v", cp)
	}

	// Restarted drain: the 400 on the continuation cursor keeps the pinned
	// boundary and hasMore without clearing events or skipping rows.
	restarted, err := call(config, cp)
	if err != nil {
		t.Fatalf("restarted: %v", err)
	}
	restartedOut := restarted.(map[string]any)
	if got := restartedOut["events"].([]any); len(got) != 1 {
		t.Fatalf("restarted events = %+v", got)
	}
	restartedCP := restartedOut["checkpoint"].(map[string]any)
	if restartedCP["since"] != "2026-01-02T04:00:00Z" || restartedOut["hasMore"] != true {
		t.Fatalf("restarted = %+v", restartedOut)
	}

	// Incomplete request_status truncates the drain after this page; the
	// pinned boundary must not jump to newest, or rows after since are lost.
	truncatedCheckpoint := map[string]any{
		"cursorField": "last_edited_time", "dataSourceId": "ds-1",
		"since": "2026-01-02T05:00:00Z", "target": target,
	}
	truncated, err := call(config, truncatedCheckpoint)
	if err != nil {
		t.Fatalf("truncated: %v", err)
	}
	truncatedOut := truncated.(map[string]any)
	if got := truncatedOut["events"].([]any); len(got) != 1 {
		t.Fatalf("truncated events = %+v", got)
	}
	truncatedCP := truncatedOut["checkpoint"].(map[string]any)
	if truncatedCP["since"] != "2026-01-02T05:00:00Z" || truncatedCP["sinceOnly"] != true || truncatedOut["hasMore"] != true {
		t.Fatalf("truncated = %+v", truncatedOut)
	}

	// Target mismatch reseeds instead of polling the old database.
	reseeded, err := call(config, map[string]any{
		"cursorField": "last_edited_time", "dataSourceId": "ds-1",
		"since": "2026-01-02T03:05:00.000Z", "target": "other-db|",
	})
	if err != nil {
		t.Fatalf("reseeded: %v", err)
	}
	rsCP := reseeded.(map[string]any)["checkpoint"].(map[string]any)
	if rsCP["since"] != "2026-01-02T03:04:30.000Z" || rsCP["target"] != target {
		t.Fatalf("reseeded checkpoint = %+v", rsCP)
	}

	if _, err := call(config, map[string]any{"cursorField": "bogus", "dataSourceId": "ds-1", "since": "2026-01-02T00:00:00Z"}); err == nil || !triggerPollIsPermanent(err) {
		t.Fatalf("invalid checkpoint err = %v", err)
	}
	wrongDS := notionTriggerTestConfig()
	wrongDS["dataSourceId"] = "99999999-9999-9999-9999-999999999999"
	if _, err := call(wrongDS, nil); err == nil || !triggerPollIsPermanent(err) {
		t.Fatalf("wrong data source err = %v", err)
	}
	missingDB := notionTriggerTestConfig()
	missingDB["databaseId"] = "00000000-0000-0000-0000-000000000000"
	if _, err := call(missingDB, nil); err == nil || !triggerPollIsPermanent(err) {
		t.Fatalf("missing database err = %v", err)
	}
	if _, err := executor.Execute(ctx, contract.TriggerExecuteRequest{
		TriggerID: "notion.on_database_page_event", Operation: models.TriggerRead, Now: now,
		Credentials: `{"accessToken":"wrong"}`, Input: map[string]any{"config": config},
	}); err == nil || !triggerPollIsConnection(err) {
		t.Fatalf("bad credentials err = %v", err)
	}
}

func TestNotionTriggerCreatedCursorEmitsPageAdded(t *testing.T) {
	executor := notionTriggerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"has_more":false,"results":[{"id":"page-new","created_time":"2026-01-02T04:01:00Z","last_edited_time":"2026-01-02T04:02:00Z","properties":{}}]}`))
	})
	config := notionTriggerTestConfig()
	config["events"] = []any{"page_added"}
	checkpoint := map[string]any{
		"cursorField": "created_time", "dataSourceId": "ds-1", "since": "2026-01-02T04:00:00Z",
		"target": "12345678-1234-1234-1234-123456789ABC|",
	}
	out, err := executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		TriggerID: "notion.on_database_page_event", Operation: models.TriggerRead,
		Now: time.Date(2026, 1, 2, 4, 3, 0, 0, time.UTC), Credentials: `{"accessToken":"nt-token"}`,
		Input: map[string]any{"config": config, "checkpoint": checkpoint},
	})
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	result := out.(map[string]any)
	events := result["events"].([]any)
	if len(events) != 1 || result["filtered"] != 0 {
		t.Fatalf("events = %+v", result)
	}
	event := events[0].(map[string]any)
	if event["dedupeKey"] != "added:page-new" || event["payload"].(map[string]any)["event"] != "page_added" {
		t.Fatalf("event = %+v", event)
	}
	if result["checkpoint"].(map[string]any)["since"] != "2026-01-02T04:01:00Z" {
		t.Fatalf("checkpoint = %+v", result["checkpoint"])
	}

	// A row whose created_time predates the boundary is not a new page, even
	// if it was edited after the checkpoint.
	oldExecutor := notionTriggerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"has_more":false,"results":[{"id":"page-old","created_time":"2026-01-02T03:59:00Z","last_edited_time":"2026-01-02T04:02:00Z","properties":{}}]}`))
	})
	oldOut, err := oldExecutor.Execute(context.Background(), contract.TriggerExecuteRequest{
		TriggerID: "notion.on_database_page_event", Operation: models.TriggerRead,
		Now: time.Date(2026, 1, 2, 4, 3, 0, 0, time.UTC), Credentials: `{"accessToken":"nt-token"}`,
		Input: map[string]any{"config": config, "checkpoint": checkpoint},
	})
	if err != nil {
		t.Fatalf("old read: %v", err)
	}
	oldResult := oldOut.(map[string]any)
	if got := oldResult["events"].([]any); len(got) != 0 || oldResult["filtered"] != 1 {
		t.Fatalf("old created row = %+v", oldResult)
	}
}

func TestNotionTriggerAdvanceKeepsIncompleteBoundary(t *testing.T) {
	since := "2026-01-02T03:00:00Z"
	checkpoint := notionTriggerCheckpoint{cursorField: "last_edited_time", since: since, sinceOnly: true}
	now := time.Date(2026, 1, 2, 3, 2, 0, 0, time.UTC)
	got := notionTriggerAdvanceCheckpoint(checkpoint, "truncated", since, true, now)
	if got.since != since || !got.sinceOnly || got.sinceExclusive {
		t.Fatalf("truncated advance = %+v, want pinned inclusive boundary", got)
	}
	newer := notionTriggerAdvanceCheckpoint(checkpoint, "truncated", "2026-01-02T03:01:00Z", true, now)
	if newer.since != since || !newer.sinceOnly || newer.sinceExclusive {
		t.Fatalf("truncated newer advance = %+v, want pinned inclusive boundary", newer)
	}
	restarted := notionTriggerAdvanceCheckpoint(notionTriggerCheckpoint{cursorField: "last_edited_time", since: since}, "restarted", "2026-01-02T03:01:00Z", true, now)
	if restarted.since != since || restarted.sinceOnly || restarted.sinceExclusive {
		t.Fatalf("restarted newer advance = %+v, want pinned boundary", restarted)
	}
	complete := notionTriggerAdvanceCheckpoint(checkpoint, "complete", since, true, now)
	if complete.since != since || complete.sinceOnly || !complete.sinceExclusive {
		t.Fatalf("complete advance = %+v, want escaped exclusive boundary", complete)
	}
	advanced := notionTriggerAdvanceCheckpoint(notionTriggerCheckpoint{cursorField: "last_edited_time", since: since}, "complete", "2026-01-02T03:01:00Z", true, now)
	if advanced.since != "2026-01-02T03:01:00Z" || advanced.sinceOnly || advanced.sinceExclusive {
		t.Fatalf("complete newer advance = %+v, want advanced boundary", advanced)
	}
}
