package feature_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/jobs"
	"app/models"
	"app/services"
	"app/services/triggers"
	"app/tests"
)

func batch4Connection(t *testing.T, client *laraveltest.Client, ws models.Workspace, service string, auth models.ConnectionAuthType, name, credentials string) {
	t.Helper()
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = service
		c.Name = name
		c.AuthType = auth
		c.Status = models.ConnectionActive
		c.SetCredentials(credentials)
	})
}

func batch4Request(client *laraveltest.Client, plain, service, triggerID string, body map[string]any) *webtest.Response {
	return batch3Execute(client, plain, service, triggerID, body)
}

func batch4Checkpoint(t *testing.T, response *webtest.Response) map[string]any {
	t.Helper()
	var decoded map[string]any
	if err := json.Unmarshal([]byte(response.Body), &decoded); err != nil {
		t.Fatalf("decode %s: %v", response.Body, err)
	}
	checkpoint, ok := decoded["checkpoint"].(map[string]any)
	if !ok {
		t.Fatalf("missing checkpoint in %s", response.Body)
	}
	return checkpoint
}

// Airtable poll trigger: seed, read with checkpoint, invalid input, and
// rejected Connection through the HTTP execute endpoint.
func TestAirtableOnRecordChangedTriggerRead(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	batch4Connection(t, client, ws, "airtable", models.AuthOAuth2, "default", `{"accessToken":"at-b4"}`)
	batch4Connection(t, client, ws, "airtable", models.AuthOAuth2, "bad", `{"accessToken":"wrong"}`)
	_, plain := triggerToken(t, client, ws, []string{"airtable.on_record_changed"})

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer at-b4" {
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
				_, _ = w.Write([]byte(`{"records":[{"id":"rec2","createdTime":"2026-01-02T00:00:00Z","fields":{"Updated":"2026-01-02T00:00:00.000Z"}}]}`))
				return
			}
		}
		_, _ = w.Write([]byte(`{"records":[{"id":"rec2","createdTime":"2026-01-02T00:00:00Z","fields":{"Updated":"2026-01-02T00:00:00.000Z"}},{"id":"rec3","createdTime":"2026-01-03T00:00:00Z","fields":{"Updated":"2026-01-03T00:00:00.000Z"}}]}`))
	}))
	t.Cleanup(server.Close)
	routeDefaultClient(t, server)

	config := map[string]any{
		"baseId": "app12345678901234", "fields": []any{},
		"maxRecordsPerPoll": float64(100), "tableIdOrName": "Tasks",
		"triggerField": "Updated",
	}
	seed := batch4Request(client, plain, "airtable", "airtable.on_record_changed", map[string]any{
		"operation": "read", "config": config,
	})
	seed.AssertStatus(200)
	checkpoint := batch4Checkpoint(t, seed)
	if checkpoint["cursor"] != "2026-01-02T00:00:00.000Z" || !strings.Contains(seed.Body, `"events":[]`) {
		t.Fatalf("seed = %s", seed.Body)
	}
	read := batch4Request(client, plain, "airtable", "airtable.on_record_changed", map[string]any{
		"operation": "read", "config": config, "checkpoint": checkpoint,
	})
	read.AssertStatus(200)
	if strings.Count(read.Body, `"dedupeKey"`) != 1 || !strings.Contains(read.Body, `"recordId":"rec3"`) {
		t.Fatalf("read = %s", read.Body)
	}
	invalid := batch4Request(client, plain, "airtable", "airtable.on_record_changed", map[string]any{
		"operation": "read", "config": config, "checkpoint": map[string]any{"cursor": "bad", "boundaryIds": []any{}},
	})
	invalid.AssertStatus(422)
	rejected := batch4Request(client, plain, "airtable", "airtable.on_record_changed", map[string]any{
		"operation": "read", "config": config, "connection": "bad",
	})
	rejected.AssertStatus(409)
}

func TestGmailOnMessageReceivedTriggerRead(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	batch4Connection(t, client, ws, "gmail", models.AuthOAuth2, "default", `{"accessToken":"gm-b4"}`)
	batch4Connection(t, client, ws, "gmail", models.AuthOAuth2, "bad", `{"accessToken":"wrong"}`)
	_, plain := triggerToken(t, client, ws, []string{"gmail.on_message_received"})

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer gm-b4" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		switch strings.TrimPrefix(r.URL.Path, "/gmail/v1") {
		case "/users/me/profile":
			_, _ = w.Write([]byte(`{"historyId":"100"}`))
		case "/users/me/labels":
			_, _ = w.Write([]byte(`{"labels":[{"id":"INBOX","name":"INBOX"}]}`))
		case "/users/me/history":
			_, _ = w.Write([]byte(`{"historyId":"110","history":[{"messagesAdded":[{"message":{"id":"m-b4"}}]}]}`))
		case "/users/me/messages/m-b4":
			_, _ = w.Write([]byte(`{"id":"m-b4","threadId":"t-b4","historyId":"105","internalDate":"1767225600000","labelIds":["INBOX"],"payload":{"headers":[{"name":"Subject","value":"Batch 4"},{"name":"From","value":"sender@example.com"}]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	routeDefaultClient(t, server)

	config := map[string]any{
		"includeDrafts": false, "includeSpamAndTrash": false, "labelNamesOrIds": []any{"INBOX"},
		"maxMessagesPerPoll": float64(25), "readStatus": "All",
	}
	seed := batch4Request(client, plain, "gmail", "gmail.on_message_received", map[string]any{
		"operation": "read", "config": config,
	})
	seed.AssertStatus(200)
	checkpoint := batch4Checkpoint(t, seed)
	if checkpoint["historyId"] != "100" {
		t.Fatalf("seed = %s", seed.Body)
	}
	read := batch4Request(client, plain, "gmail", "gmail.on_message_received", map[string]any{
		"operation": "read", "config": config, "checkpoint": checkpoint,
	})
	read.AssertStatus(200)
	if !strings.Contains(read.Body, `"messageId":"m-b4"`) || !strings.Contains(read.Body, `"historyId":"110"`) {
		t.Fatalf("read = %s", read.Body)
	}
	invalid := batch4Request(client, plain, "gmail", "gmail.on_message_received", map[string]any{
		"operation": "read", "config": config, "checkpoint": map[string]any{"messageOffset": -1},
	})
	invalid.AssertStatus(422)
	rejected := batch4Request(client, plain, "gmail", "gmail.on_message_received", map[string]any{
		"operation": "read", "config": config, "connection": "bad",
	})
	rejected.AssertStatus(409)
}

func TestGooglecalendarOnEventChangedTriggerRead(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	batch4Connection(t, client, ws, "googlecalendar", models.AuthOAuth2, "default", `{"accessToken":"gc-b4"}`)
	batch4Connection(t, client, ws, "googlecalendar", models.AuthOAuth2, "bad", `{"accessToken":"wrong"}`)
	_, plain := triggerToken(t, client, ws, []string{"googlecalendar.on_event_changed"})

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer gc-b4" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if strings.TrimPrefix(r.URL.Path, "/calendar/v3") != "/calendars/primary/events" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("content-type", "application/json")
		if r.URL.Query().Get("syncToken") == "" {
			_, _ = w.Write([]byte(`{"nextSyncToken":"sync-b4"}`))
			return
		}
		_, _ = w.Write([]byte(`{"nextSyncToken":"sync-b4-2","items":[
			{"id":"evt-b4","status":"confirmed","created":"2026-01-01T00:00:00Z","updated":"2026-01-01T00:00:00Z","summary":"Daily standup","start":{"dateTime":"2026-01-02T09:00:00Z"},"end":{"dateTime":"2026-01-02T09:15:00Z"}}
		]}`))
	}))
	t.Cleanup(server.Close)
	routeDefaultClient(t, server)

	config := map[string]any{
		"calendarId": "primary", "changes": []any{"created", "updated", "cancelled"},
		"matchTerm": "standup", "maxEventsPerPoll": float64(100),
	}
	seed := batch4Request(client, plain, "googlecalendar", "googlecalendar.on_event_changed", map[string]any{
		"operation": "read", "config": config,
	})
	seed.AssertStatus(200)
	checkpoint := batch4Checkpoint(t, seed)
	if checkpoint["syncToken"] != "sync-b4" {
		t.Fatalf("seed = %s", seed.Body)
	}
	read := batch4Request(client, plain, "googlecalendar", "googlecalendar.on_event_changed", map[string]any{
		"operation": "read", "config": config, "checkpoint": checkpoint,
	})
	read.AssertStatus(200)
	if !strings.Contains(read.Body, `"eventId":"evt-b4"`) || !strings.Contains(read.Body, `"changeType":"created"`) {
		t.Fatalf("read = %s", read.Body)
	}
	invalid := batch4Request(client, plain, "googlecalendar", "googlecalendar.on_event_changed", map[string]any{
		"operation": "read", "config": config, "checkpoint": map[string]any{},
	})
	invalid.AssertStatus(422)
	rejected := batch4Request(client, plain, "googlecalendar", "googlecalendar.on_event_changed", map[string]any{
		"operation": "read", "config": config, "connection": "bad",
	})
	rejected.AssertStatus(409)
}

func TestGooglesheetsOnRowAddedTriggerRead(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	batch4Connection(t, client, ws, "googlesheets", models.AuthOAuth2, "default", `{"accessToken":"gs-b4"}`)
	batch4Connection(t, client, ws, "googlesheets", models.AuthOAuth2, "bad", `{"accessToken":"wrong"}`)
	_, plain := triggerToken(t, client, ws, []string{"googlesheets.on_row_added"})

	fullScanCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer gs-b4" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		switch {
		case strings.TrimPrefix(r.URL.Path, "/v4") == "/spreadsheets/sheet-b4" && r.URL.Query().Get("fields") != "":
			_, _ = w.Write([]byte(`{"sheets":[{"properties":{"sheetId":7,"title":"Data","sheetType":"GRID","gridProperties":{"rowCount":10}}}]}`))
		case strings.Contains(r.URL.Path, "!A1:B1"):
			_, _ = w.Write([]byte(`{"values":[["Name","Email"]]}`))
		case strings.Contains(r.URL.Path, "!A2:B10"):
			fullScanCalls++
			if fullScanCalls == 1 {
				_, _ = w.Write([]byte(`{"values":[["a","b"]]}`))
				return
			}
			_, _ = w.Write([]byte(`{"values":[["a","b"],["c","d"]]}`))
		case strings.Contains(r.URL.Path, "!A3:B10"):
			_, _ = w.Write([]byte(`{"values":[["c","d"]]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	routeDefaultClient(t, server)

	config := map[string]any{
		"columnRange": "A:B", "dateTimeRender": "FORMATTED_STRING",
		"firstDataRow": float64(2), "headerRow": float64(1), "maxRowsPerPoll": float64(100),
		"sheet": "Data", "spreadsheetId": "sheet-b4", "valueRender": "UNFORMATTED_VALUE",
	}
	seed := batch4Request(client, plain, "googlesheets", "googlesheets.on_row_added", map[string]any{
		"operation": "read", "config": config,
	})
	seed.AssertStatus(200)
	checkpoint := batch4Checkpoint(t, seed)
	if checkpoint["lastRowNumber"] != float64(2) {
		t.Fatalf("seed = %s", seed.Body)
	}
	read := batch4Request(client, plain, "googlesheets", "googlesheets.on_row_added", map[string]any{
		"operation": "read", "config": config, "checkpoint": checkpoint,
	})
	read.AssertStatus(200)
	if !strings.Contains(read.Body, `"rowNumber":3`) || !strings.Contains(read.Body, `"Name":"c"`) {
		t.Fatalf("read = %s", read.Body)
	}
	invalid := batch4Request(client, plain, "googlesheets", "googlesheets.on_row_added", map[string]any{
		"operation": "read", "config": config, "checkpoint": map[string]any{"lastRowNumber": "bad"},
	})
	invalid.AssertStatus(422)
	rejected := batch4Request(client, plain, "googlesheets", "googlesheets.on_row_added", map[string]any{
		"operation": "read", "config": config, "connection": "bad",
	})
	rejected.AssertStatus(409)
}

func TestLinearOnIssueChangedTriggerOptionsAndRead(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	batch4Connection(t, client, ws, "linear", models.AuthAPIKey, "default", `{"apiKey":"lin-b4"}`)
	batch4Connection(t, client, ws, "linear", models.AuthAPIKey, "bad", `{"apiKey":"wrong"}`)
	_, plain := triggerToken(t, client, ws, []string{"linear.on_issue_changed"})

	teamID := "11111111-1111-4111-8111-111111111111"
	stateID := "22222222-2222-4222-8222-222222222222"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "lin-b4" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/graphql" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("content-type", "application/json")
		var body struct {
			Query string `json:"query"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch {
		case strings.Contains(body.Query, "LinearTeams"):
			_, _ = w.Write([]byte(`{"data":{"teams":{"nodes":[{"id":"` + teamID + `","name":"Core","key":"CORE"}],"pageInfo":{"hasNextPage":false}}}}`))
		case strings.Contains(body.Query, "LinearTeam("):
			_, _ = w.Write([]byte(`{"data":{"team":{"id":"` + teamID + `"}}}`))
		case strings.Contains(body.Query, "LinearIssueChanges"):
			_, _ = w.Write([]byte(`{"data":{"team":{"id":"` + teamID + `","issues":{
				"nodes":[{"id":"33333333-3333-4333-8333-333333333333","identifier":"CORE-1","title":"Poll","url":"https://linear.app/core/issue/CORE-1","createdAt":"2026-01-01T00:00:00.000Z","updatedAt":"2026-01-02T00:00:00.000Z","state":{"id":"` + stateID + `","name":"Todo","type":"unstarted"}}],
				"pageInfo":{"hasNextPage":false}
			}}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	routeDefaultClient(t, server)

	config := map[string]any{"teamId": teamID, "stateIds": []any{stateID}}
	options := batch4Request(client, plain, "linear", "linear.on_issue_changed", map[string]any{
		"operation": "options", "config": map[string]any{}, "field": "teamId",
	})
	options.AssertStatus(200)
	if !strings.Contains(options.Body, "Core (CORE)") {
		t.Fatalf("options = %s", options.Body)
	}
	seed := batch4Request(client, plain, "linear", "linear.on_issue_changed", map[string]any{
		"operation": "read", "config": config,
	})
	seed.AssertStatus(200)
	checkpoint := batch4Checkpoint(t, seed)
	if checkpoint["startedAt"] != checkpoint["since"] {
		t.Fatalf("seed = %s", seed.Body)
	}
	checkpoint = map[string]any{"startedAt": "2026-01-01T00:00:00.000Z", "since": "2026-01-01T00:00:00.000Z"}
	read := batch4Request(client, plain, "linear", "linear.on_issue_changed", map[string]any{
		"operation": "read", "config": config, "checkpoint": checkpoint,
	})
	read.AssertStatus(200)
	if !strings.Contains(read.Body, `"identifier":"CORE-1"`) {
		t.Fatalf("read = %s", read.Body)
	}
	invalid := batch4Request(client, plain, "linear", "linear.on_issue_changed", map[string]any{
		"operation": "read", "config": map[string]any{"teamId": "invalid", "stateIds": []any{}},
	})
	invalid.AssertStatus(422)
	rejected := batch4Request(client, plain, "linear", "linear.on_issue_changed", map[string]any{
		"operation": "read", "config": config, "connection": "bad",
	})
	rejected.AssertStatus(409)
}

func TestLinearOnIssueChangedBackgroundPollUsesSavedConfig(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	batch4Connection(t, client, ws, "linear", models.AuthAPIKey, "default", `{"apiKey":"lin-b4"}`)
	token, _ := triggerToken(t, client, ws, []string{"linear.on_issue_changed"})

	teamID := "11111111-1111-4111-8111-111111111111"
	var queriedTeamID string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "lin-b4" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		var body struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if strings.Contains(body.Query, "LinearTeam(") {
			queriedTeamID, _ = body.Variables["teamId"].(string)
			_, _ = w.Write([]byte(`{"data":{"team":{"id":"` + teamID + `"}}}`))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(server.Close)
	routeDefaultClient(t, server)

	subscription, err := services.From(client.Context()).Triggers.Subscribe(client.Context(), token, triggers.SubscribeTriggerInput{
		TriggerID: "linear.on_issue_changed", Operation: models.TriggerRead,
		Config: map[string]any{"teamId": teamID},
	})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	client.Attempt(jobs.PollTriggers{TriggerID: subscription.ID}).AssertSucceeded()
	if queriedTeamID != teamID {
		t.Fatalf("background poll queried team %q, want %q", queriedTeamID, teamID)
	}
}
