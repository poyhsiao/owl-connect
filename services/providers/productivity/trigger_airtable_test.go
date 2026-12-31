package productivity

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"app/models"
	"app/services/contract"
)

func airtableTestExecutor(t *testing.T, handler http.HandlerFunc) *AirtableTriggerExecutor {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	executor := NewAirtableTriggerExecutor()
	executor.baseURL = server.URL
	executor.client = server.Client()
	return executor
}

func airtableTestConfig() map[string]any {
	return map[string]any{
		"baseId":            "app12345678901234",
		"fields":            []any{"Name"},
		"formula":           "",
		"maxRecordsPerPoll": float64(100),
		"tableIdOrName":     "Tasks",
		"triggerField":      "Updated",
		"view":              "",
	}
}

func TestAirtableTriggerSeedPollAndFailures(t *testing.T) {
	ctx := context.Background()
	credentials := `{"accessToken":"at-token"}`
	config := airtableTestConfig()
	var seedBody map[string]any
	var pollBody map[string]any

	executor := airtableTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer at-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/v0/app12345678901234/Tasks/listRecords" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("content-type", "application/json")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if sort, ok := body["sort"].([]any); ok && len(sort) > 0 {
			if direction, _ := sort[0].(map[string]any)["direction"].(string); direction == "desc" {
				seedBody = body
				_, _ = w.Write([]byte(`{"records":[{"id":"rec2","createdTime":"2026-01-01T00:00:00Z","fields":{"Updated":"2026-01-02T00:00:00.000Z"}},{"id":"rec1","createdTime":"2026-01-01T00:00:00Z","fields":{"Updated":"2026-01-01T00:00:00.000Z"}}]}`))
				return
			}
		}
		pollBody = body
		_, _ = w.Write([]byte(`{"records":[{"id":"rec2","createdTime":"2026-01-02T00:00:00Z","fields":{"Updated":"2026-01-02T00:00:00.000Z"}},{"id":"rec3","createdTime":"2026-01-03T00:00:00Z","fields":{"Updated":"2026-01-03T00:00:00.000Z"}},{"id":"rec4","createdTime":"2026-01-04T00:00:00Z","fields":{"Name":"no time"}}]}`))
	})
	call := func(checkpoint any) (any, error) {
		return executor.Execute(ctx, contract.TriggerExecuteRequest{
			TriggerID: "airtable.on_record_changed", Operation: models.TriggerRead,
			Credentials: credentials, Input: map[string]any{"config": config, "checkpoint": checkpoint},
		})
	}

	seed, err := call(nil)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	seedOut := seed.(map[string]any)
	seedCP := seedOut["checkpoint"].(map[string]any)
	if len(seedOut["events"].([]any)) != 0 || seedCP["cursor"] != "2026-01-02T00:00:00.000Z" {
		t.Fatalf("seed = %+v", seedOut)
	}
	if seedBody["filterByFormula"] != `AND(NOT({Updated} = BLANK()))` {
		t.Fatalf("seed formula = %v", seedBody["filterByFormula"])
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
	first := events[0].(map[string]any)
	if first["dedupeKey"] != "rec3:2026-01-03T00:00:00.000Z" {
		t.Fatalf("dedupeKey = %v", first["dedupeKey"])
	}
	payload := first["payload"].(map[string]any)
	if payload["recordId"] != "rec3" || payload["triggerFieldValue"] != "2026-01-03T00:00:00.000Z" {
		t.Fatalf("payload = %+v", payload)
	}
	nextCP := out["checkpoint"].(map[string]any)
	if nextCP["cursor"] != "2026-01-03T00:00:00.000Z" || len(nextCP["boundaryIds"].([]any)) != 1 {
		t.Fatalf("next checkpoint = %+v", nextCP)
	}
	if pollBody["offset"] != nil {
		t.Fatalf("unexpected poll offset: %+v", pollBody)
	}

	if _, err := call(map[string]any{"cursor": "bad", "boundaryIds": []any{}}); err == nil || !triggerPollIsPermanent(err) {
		t.Fatalf("invalid checkpoint err = %v", err)
	}
	if _, err := executor.Execute(ctx, contract.TriggerExecuteRequest{
		TriggerID: "airtable.on_record_changed", Operation: models.TriggerRead,
		Credentials: `{"accessToken":"wrong"}`, Input: map[string]any{"config": config},
	}); err == nil || !triggerPollIsConnection(err) {
		t.Fatalf("bad credentials err = %v", err)
	}
}

func triggerPollIsPermanent(err error) bool {
	var re *contract.RuntimeError
	return asRuntimeError(err, &re) && re.Code == contract.ErrInvalidInput.Code
}

func triggerPollIsConnection(err error) bool {
	var re *contract.RuntimeError
	return asRuntimeError(err, &re) && re.Code == contract.ErrTriggerConnectionError.Code
}

func asRuntimeError(err error, target **contract.RuntimeError) bool {
	return errors.As(err, target)
}
