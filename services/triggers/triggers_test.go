package triggers

import (
	"strings"
	"testing"

	"go.laravel.com/db"

	"app/models"
)

func TestCheckpointFromCapsPollPageAtHundredEvents(t *testing.T) {
	events := make([]any, 150)
	for i := range events {
		events[i] = map[string]any{"cursor": "cursor-" + itoa(i+1)}
	}
	out := map[string]any{"events": events, "nextCursor": "cursor-150"}
	bounded, err := limitPollOutput(out)
	if err != nil {
		t.Fatalf("limitPollOutput: %v", err)
	}
	record := bounded.(map[string]any)
	if len(record["events"].([]any)) != maxEventsPerPoll {
		t.Fatalf("events = %d, want %d", len(record["events"].([]any)), maxEventsPerPoll)
	}
	if record["hasMore"] != true || record["nextCursor"] != "cursor-100" {
		t.Fatalf("bounded = %+v", record)
	}
	cursor, ok := checkpointFrom(record)
	if !ok || cursor != "cursor-100" {
		t.Fatalf("checkpoint = %q ok=%v, want cursor-100", cursor, ok)
	}
}

func TestCheckpointFromAcceptsJSONCheckpoint(t *testing.T) {
	cursor, ok := checkpointFrom(map[string]any{"checkpoint": map[string]any{"historyId": "100"}, "events": []any{}})
	if !ok || cursor != `{"historyId":"100"}` {
		t.Fatalf("checkpoint = %q ok=%v", cursor, ok)
	}
}

func TestLimitPollOutputRejectsOversizedDedupeAndCheckpoint(t *testing.T) {
	if _, err := limitPollOutput(map[string]any{"dedupeKey": strings.Repeat("x", maximumDedupeKeyBytes+1)}); err == nil {
		t.Fatal("expected oversized dedupe key to be rejected")
	}
	if _, err := limitPollOutput(map[string]any{"checkpoint": strings.Repeat("x", maximumCheckpointBytes)}); err == nil {
		t.Fatal("expected oversized checkpoint to be rejected")
	}
	if _, err := limitPollOutput(map[string]any{"events": []any{map[string]any{"dedupeKey": ""}}}); err == nil {
		t.Fatal("expected empty dedupe key to be rejected")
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
