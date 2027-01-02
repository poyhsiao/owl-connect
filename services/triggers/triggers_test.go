package triggers

import (
	"strings"
	"testing"

	"go.laravel.com/db"

	"app/models"
)

// BDD triggers-files-mcp.feature scenarios 8
func TestNormalizePollPageTruncatesAndOverridesStaleNextCursor(t *testing.T) {
	events := make([]any, 150)
	for i := range events {
		events[i] = map[string]any{"cursor": "cursor-" + itoa(i+1)}
	}
	page, err := normalizePollPage(map[string]any{"events": events, "nextCursor": "cursor-150"})
	if err != nil {
		t.Fatalf("normalizePollPage: %v", err)
	}
	record := page.Output.(map[string]any)
	if len(record["events"].([]any)) != maxEventsPerPoll {
		t.Fatalf("events = %d, want %d", len(record["events"].([]any)), maxEventsPerPoll)
	}
	if !page.HasMore || record["hasMore"] != true || record["nextCursor"] != "cursor-100" {
		t.Fatalf("page = %+v, record = %+v", page, record)
	}
	if page.Checkpoint != "cursor-100" {
		t.Fatalf("checkpoint = %q, want cursor-100", page.Checkpoint)
	}
}

func TestNormalizePollPagePrefersHundredthEventCursorOverStaleNextCursor(t *testing.T) {
	events := make([]any, maxEventsPerPoll)
	for i := range events {
		events[i] = map[string]any{"cursor": "cursor-" + itoa(i+1)}
	}
	page, err := normalizePollPage(map[string]any{"events": events, "nextCursor": "cursor-150"})
	if err != nil {
		t.Fatalf("normalizePollPage: %v", err)
	}
	record := page.Output.(map[string]any)
	if page.Checkpoint != "cursor-100" || record["nextCursor"] != "cursor-100" {
		t.Fatalf("checkpoint = %q, nextCursor = %v, want cursor-100", page.Checkpoint, record["nextCursor"])
	}
}

func TestNormalizePollPageClearsStaleNextCursorAtHundredEventsWithoutEventCursor(t *testing.T) {
	events := make([]any, maxEventsPerPoll)
	for i := range events {
		events[i] = map[string]any{"id": "evt-" + itoa(i+1)}
	}
	page, err := normalizePollPage(map[string]any{
		"events":     events,
		"nextCursor": "cursor-150",
		"checkpoint": "checkpoint-150",
	})
	if err != nil {
		t.Fatalf("normalizePollPage: %v", err)
	}
	record := page.Output.(map[string]any)
	if page.Checkpoint != "" {
		t.Fatalf("checkpoint = %q, want empty", page.Checkpoint)
	}
	if _, stale := record["nextCursor"]; stale {
		t.Fatalf("stale nextCursor retained: %+v", record)
	}
}

func TestNormalizePollPageClearsStaleNextCursorWhenTruncatedWithoutEventCursor(t *testing.T) {
	events := make([]any, 150)
	for i := range events {
		events[i] = map[string]any{"id": "evt-" + itoa(i+1)}
	}
	page, err := normalizePollPage(map[string]any{"events": events, "nextCursor": "cursor-150"})
	if err != nil {
		t.Fatalf("normalizePollPage: %v", err)
	}
	record := page.Output.(map[string]any)
	if len(record["events"].([]any)) != maxEventsPerPoll {
		t.Fatalf("events = %d, want %d", len(record["events"].([]any)), maxEventsPerPoll)
	}
	if !page.HasMore || record["hasMore"] != true {
		t.Fatalf("page = %+v, record = %+v, want hasMore", page, record)
	}
	if page.Checkpoint != "" {
		t.Fatalf("checkpoint = %q, want empty", page.Checkpoint)
	}
	if _, stale := record["nextCursor"]; stale {
		t.Fatalf("stale nextCursor retained: %+v", record)
	}
}

// BDD triggers-files-mcp.feature scenarios 9
func TestNormalizePollPageDoesNotAdvanceWithoutCursor(t *testing.T) {
	page, err := normalizePollPage(map[string]any{"events": []any{map[string]any{"id": "evt-1"}}, "hasMore": true})
	if err != nil {
		t.Fatalf("normalizePollPage: %v", err)
	}
	if !page.HasMore || page.Checkpoint != "" {
		t.Fatalf("page = %+v, want hasMore without checkpoint", page)
	}
}

func TestNormalizePollPageDerivesJSONCheckpoint(t *testing.T) {
	page, err := normalizePollPage(map[string]any{"checkpoint": map[string]any{"historyId": "100"}, "events": []any{}})
	if err != nil {
		t.Fatalf("normalizePollPage: %v", err)
	}
	if page.Checkpoint != `{"historyId":"100"}` {
		t.Fatalf("checkpoint = %q", page.Checkpoint)
	}
}

func TestNormalizePollPageEnforcesByteCeilings(t *testing.T) {
	if _, err := normalizePollPage(map[string]any{"dedupeKey": strings.Repeat("x", maximumDedupeKeyBytes)}); err != nil {
		t.Fatalf("1024-byte dedupe key rejected: %v", err)
	}
	if _, err := normalizePollPage(map[string]any{"dedupeKey": strings.Repeat("x", maximumDedupeKeyBytes+1)}); err == nil {
		t.Fatal("expected oversized dedupe key to be rejected")
	}
	if _, err := normalizePollPage(map[string]any{"events": []any{map[string]any{"dedupeKey": ""}}}); err == nil {
		t.Fatal("expected empty event dedupe key to be rejected")
	}
	if _, err := normalizePollPage(map[string]any{"checkpoint": strings.Repeat("x", maximumCheckpointBytes-2)}); err != nil {
		t.Fatalf("64 KiB JSON checkpoint rejected: %v", err)
	}
	if _, err := normalizePollPage(map[string]any{"checkpoint": strings.Repeat("x", maximumCheckpointBytes)}); err == nil {
		t.Fatal("expected oversized checkpoint to be rejected")
	}
	events := make([]any, maxEventsPerPoll+1)
	for i := range events {
		events[i] = map[string]any{"cursor": "c-" + itoa(i+1)}
	}
	events[maxEventsPerPoll-1] = map[string]any{"cursor": strings.Repeat("x", maximumCheckpointBytes+1)}
	if _, err := normalizePollPage(map[string]any{"events": events}); err == nil {
		t.Fatal("expected oversized derived checkpoint to be rejected")
	}
}

func TestTriggerInputNestsConfigForPollExecutors(t *testing.T) {
	checkpoint := `{"historyId":"100"}`
	in := triggerInput(&models.Trigger{
		Config:     db.JSON[map[string]any]{V: map[string]any{"teamId": "t1", "secret": "s1"}},
		Checkpoint: &checkpoint,
	})
	config, ok := in["config"].(map[string]any)
	if !ok || config["teamId"] != "t1" {
		t.Fatalf("nested config = %v", in["config"])
	}
	if _, leaked := config["secret"]; leaked {
		t.Fatal("secret leaked into nested config")
	}
	if in["cursor"] != checkpoint || in["teamId"] != "t1" {
		t.Fatalf("input = %+v", in)
	}
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	var digits []byte
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}

func TestResolveTriggerConfigValidatesSchemaAndRejectsUnknownFields(t *testing.T) {
	inputs := []map[string]any{
		{
			"handle":     "channelId",
			"jsonSchema": map[string]any{"type": "string", "pattern": "^[CDG][A-Z0-9]{2,31}$"},
			"nullable":   false,
		},
		{
			"handle":     "limit",
			"jsonSchema": map[string]any{"type": "integer", "minimum": 1, "maximum": 100},
			"nullable":   false,
			"value":      float64(15),
		},
	}
	resolved, err := resolveTriggerConfig(inputs, map[string]any{"channelId": "C123"}, false)
	if err != nil {
		t.Fatalf("resolve default: %v", err)
	}
	if resolved["channelId"] != "C123" || resolved["limit"] != float64(15) {
		t.Fatalf("resolved = %+v", resolved)
	}
	if _, err := resolveTriggerConfig(inputs, map[string]any{"channelId": "bad id"}, false); err == nil {
		t.Fatal("expected invalid channelId pattern to be rejected")
	}
	if _, err := resolveTriggerConfig(inputs, map[string]any{"channelId": "C123", "unknown": true}, false); err == nil {
		t.Fatal("expected unknown field to be rejected")
	}
}
