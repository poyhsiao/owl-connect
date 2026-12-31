package productivity

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
)

func googlesheetsTestExecutor(t *testing.T, handler http.HandlerFunc) *GooglesheetsTriggerExecutor {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	executor := NewGooglesheetsTriggerExecutor()
	executor.baseURL = server.URL
	executor.client = server.Client()
	return executor
}

func googlesheetsTestConfig() map[string]any {
	return map[string]any{
		"columnRange":    "A:B",
		"dateTimeRender": "FORMATTED_STRING",
		"firstDataRow":   float64(2),
		"headerRow":      float64(1),
		"maxRowsPerPoll": float64(100),
		"sheet":          "Data",
		"spreadsheetId":  "https://docs.google.com/spreadsheets/d/sheet123/edit",
		"valueRender":    "UNFORMATTED_VALUE",
	}
}

func TestGooglesheetsTriggerSeedPollAndFailures(t *testing.T) {
	ctx := context.Background()
	credentials := `{"accessToken":"gs-token"}`
	config := googlesheetsTestConfig()

	fullScanCalls := 0
	executor := googlesheetsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer gs-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		switch {
		case r.URL.Path == "/spreadsheets/sheet123" && r.URL.Query().Get("fields") != "":
			_, _ = w.Write([]byte(`{"sheets":[{"properties":{"sheetId":7,"title":"Data","sheetType":"GRID","gridProperties":{"rowCount":10}}}]}`))
		case strings.Contains(r.URL.Path, "!A1:B1"):
			_, _ = w.Write([]byte(`{"values":[["Name","Email"]]}`))
		case strings.Contains(r.URL.Path, "!A2:B10"):
			fullScanCalls++
			if fullScanCalls == 1 {
				_, _ = w.Write([]byte(`{"values":[["a","b"]]}`))
				return
			}
			_, _ = w.Write([]byte(`{"values":[["a","b"],["c","d"],["e","f"],["",""]]}`))
		case strings.Contains(r.URL.Path, "!A3:B10"):
			_, _ = w.Write([]byte(`{"values":[["c","d"],["e","f"],["g","h"],["",""]]}`))
		default:
			http.NotFound(w, r)
		}
	})
	call := func(checkpoint any) (any, error) {
		return executor.Execute(ctx, contract.TriggerExecuteRequest{
			TriggerID: "googlesheets.on_row_added", Operation: models.TriggerRead,
			Credentials: credentials, Input: map[string]any{"config": config, "checkpoint": checkpoint},
		})
	}

	seed, err := call(nil)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	seedCP := seed.(map[string]any)["checkpoint"].(map[string]any)
	if seedCP["lastRowNumber"] != 2 || seedCP["sheetId"] != 7 {
		t.Fatalf("seed = %+v", seed)
	}

	read, err := call(seedCP)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	out := read.(map[string]any)
	events := out["events"].([]any)
	if len(events) != 2 || out["filtered"] != 1 {
		t.Fatalf("events = %d filtered = %v", len(events), out["filtered"])
	}
	payload := events[0].(map[string]any)["payload"].(map[string]any)
	if payload["rowNumber"] != 3 || payload["row"].(map[string]any)["Name"] != "c" {
		t.Fatalf("payload = %+v", payload)
	}
	if !strings.HasPrefix(events[0].(map[string]any)["dedupeKey"].(string), "7:3:") {
		t.Fatalf("dedupeKey = %v", events[0].(map[string]any)["dedupeKey"])
	}
	if out["checkpoint"].(map[string]any)["lastRowNumber"] != 5 {
		t.Fatalf("checkpoint = %+v", out["checkpoint"])
	}
	single := googlesheetsResolveConfig(map[string]any{"columnRange": "A", "firstDataRow": float64(2), "headerRow": float64(1)})
	if single.colStart != "A" || single.colEnd != "A" {
		t.Fatalf("single column range = %+v", single)
	}

	if _, err := call(map[string]any{"lastRowNumber": "bad", "sheetId": 7, "spreadsheetId": "sheet123"}); err == nil || !triggerPollIsPermanent(err) {
		t.Fatalf("invalid checkpoint err = %v", err)
	}
	missingTab := map[string]any{}
	for k, v := range config {
		missingTab[k] = v
	}
	missingTab["sheet"] = "Missing"
	if _, err := executor.Execute(ctx, contract.TriggerExecuteRequest{
		TriggerID: "googlesheets.on_row_added", Operation: models.TriggerRead,
		Credentials: credentials, Input: map[string]any{"config": missingTab},
	}); err == nil || !triggerPollIsPermanent(err) {
		t.Fatalf("missing tab err = %v", err)
	}
	if _, err := executor.Execute(ctx, contract.TriggerExecuteRequest{
		TriggerID: "googlesheets.on_row_added", Operation: models.TriggerRead,
		Credentials: `{"accessToken":"wrong"}`, Input: map[string]any{"config": config},
	}); err == nil || !triggerPollIsConnection(err) {
		t.Fatalf("bad credentials err = %v", err)
	}
}
