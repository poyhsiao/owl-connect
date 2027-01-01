// BDD console-i18n.feature scenarios 6-7: Console Runs filtering, cursor paging and detail.

package feature_test

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"app/database/factories"
	"app/models"
	"app/services/workspace"
	"app/tests"

	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
)

func createRun(t *testing.T, client *laraveltest.Client, run *models.Run) *models.Run {
	t.Helper()
	if err := model.Create(client.Context(), run); err != nil {
		t.Fatalf("create run: %v", err)
	}
	return run
}

type consoleRunView struct {
	ID             string          `json:"id"`
	Service        string          `json:"service"`
	ActionID       string          `json:"actionId"`
	Caller         string          `json:"caller"`
	OK             bool            `json:"ok"`
	CreatedAtLabel string          `json:"createdAtLabel"`
	DurationMs     *int            `json:"durationMs"`
	ConnectionID   *int64          `json:"connectionId"`
	ConnectionName *string         `json:"connectionName"`
	RuntimeTokenID *int64          `json:"runtimeTokenId"`
	Policy         json.RawMessage `json:"policy"`
	InputSummary   *string         `json:"inputSummary"`
	OutputSummary  *string         `json:"outputSummary"`
	ErrorCode      string          `json:"errorCode"`
	ErrorMessage   *string         `json:"errorMessage"`
}

type consoleRunPage struct {
	Items      []consoleRunView `json:"items"`
	NextCursor string           `json:"nextCursor"`
}

func TestConsoleRunsServiceOptionsAggregateLegacyAndFullHistory(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	user := client.Create(factories.User)
	ws, err := workspace.ProvisionPersonalWorkspace(client.Context(), &user)
	if err != nil {
		t.Fatalf("provision: %v", err)
	}
	browser := client.ActingAs(&user)

	created := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
	for i := 1; i <= 60; i++ {
		createRun(t, client, &models.Run{
			WorkspaceID: ws.ID, Provider: "example", Service: "example", Action: "example.echo",
			Kind: models.RunKindAction, Caller: models.CallerHTTP, Status: models.RunSuccess,
			CreatedAt: created.Add(time.Duration(i) * time.Second), UpdatedAt: created.Add(time.Duration(i) * time.Second),
		})
	}
	for i := 1; i <= 2; i++ {
		createRun(t, client, &models.Run{
			WorkspaceID: ws.ID, Provider: "slack", Service: "", Action: "slack.post_message",
			Kind: models.RunKindAction, Caller: models.CallerMCP, Status: models.RunSuccess,
			CreatedAt: created.Add(time.Duration(60+i) * time.Second), UpdatedAt: created.Add(time.Duration(60+i) * time.Second),
		})
	}

	page := browser.Get("/console/runs").AssertOK().AssertInertia("console/Console")
	page.AssertProp("data.serviceOptions.0.service", "example")
	page.AssertProp("data.serviceOptions.0.count", float64(60))
	page.AssertProp("data.serviceOptions.1.service", "slack")
	page.AssertProp("data.serviceOptions.1.count", float64(2))

	filtered := browser.GetJSON("/api/console/runs?service=slack")
	filtered.AssertStatus(200)
	var legacyPage consoleRunPage
	if err := json.Unmarshal([]byte(filtered.Body), &legacyPage); err != nil {
		t.Fatalf("decode legacy runs: %v", err)
	}
	if len(legacyPage.Items) != 2 || legacyPage.Items[0].Service != "slack" {
		t.Fatalf("legacy service filter = %s, want 2 slack runs", filtered.Body)
	}
}

func TestConsoleRunsInertiaProvidesFilteredInitialPage(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	user := client.Create(factories.User)
	ws, err := workspace.ProvisionPersonalWorkspace(client.Context(), &user)
	if err != nil {
		t.Fatalf("provision: %v", err)
	}
	if err := model.Update(client.Context(), ws, map[string]any{"timezone": "Asia/Taipei"}); err != nil {
		t.Fatalf("timezone: %v", err)
	}
	other := client.Create(factories.Workspace)

	conn := client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "slack"
		c.Name = "team-hook"
		c.AuthType = models.AuthNoAuth
		c.Status = models.ConnectionActive
	})
	created := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
	duration := 42
	input, output := `{"text":"hello"}`, `{"ok":true}`
	createRun(t, client, &models.Run{
		WorkspaceID: ws.ID, Provider: "slack", Service: "slack", Action: "slack.post_message",
		Kind: models.RunKindAction, Caller: models.CallerHTTP, Status: models.RunSuccess,
		CreatedAt: created, UpdatedAt: created, DurationMs: &duration,
		ConnectionID: &conn.ID, InputSummary: &input, OutputSummary: &output,
	})
	createRun(t, client, &models.Run{
		WorkspaceID: ws.ID, Provider: "gmail", Service: "gmail", Action: "gmail.send",
		Kind: models.RunKindAction, Caller: models.CallerMCP, Status: models.RunFailed,
		CreatedAt: created.Add(time.Second), UpdatedAt: created.Add(time.Second),
	})
	createRun(t, client, &models.Run{
		WorkspaceID: other.ID, Provider: "slack", Service: "slack", Action: "slack.post_message",
		Kind: models.RunKindAction, Caller: models.CallerHTTP, Status: models.RunSuccess,
		CreatedAt: created.Add(2 * time.Second), UpdatedAt: created.Add(2 * time.Second),
	})

	browser := client.ActingAs(&user)
	page := browser.Get("/console/runs").AssertOK().AssertInertia("console/Console")
	page.AssertProp("data.runs.0.actionId", "gmail.send")
	page.AssertProp("data.runs.0.createdAtLabel", "2026-01-02 11:04 CST")
	page.AssertProp("data.runs.1.actionId", "slack.post_message")
	page.AssertProp("data.runs.1.durationMs", 42)
	page.AssertProp("data.runs.1.connectionName", "team-hook")
	page.AssertProp("data.filters.service", "")
	page.AssertProp("data.nextCursor", "")
	if !strings.Contains(page.Body, `"serviceOptions"`) || !strings.Contains(page.Body, `"service":"gmail"`) {
		t.Fatal("console runs page is missing service filter options")
	}

	filtered := browser.Get("/console/runs?service=slack&actionId=slack.post_message&caller=http&ok=true").
		AssertOK().AssertInertia("console/Console")
	filtered.AssertProp("data.runs.0.actionId", "slack.post_message")
	filtered.AssertProp("data.filters.service", "slack")
	filtered.AssertProp("data.filters.actionId", "slack.post_message")
	filtered.AssertProp("data.filters.caller", "http")
	filtered.AssertProp("data.filters.ok", "true")
	if strings.Contains(filtered.Body, "gmail.send") {
		t.Fatal("filtered console runs included a non-matching action")
	}
	if !strings.Contains(filtered.Body, `"service":"gmail"`) {
		t.Fatal("filtered console runs dropped other services from filter options")
	}

	invalid := browser.Get("/console/runs?service=slack&ok=maybe").AssertOK().AssertInertia("console/Console")
	invalid.AssertProp("data.filters.service", "slack")
	invalid.AssertProp("data.filters.ok", "")
}

func TestConsoleRunsJSONFiltersPagination(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	user := client.Create(factories.User)
	ws, err := workspace.ProvisionPersonalWorkspace(client.Context(), &user)
	if err != nil {
		t.Fatalf("provision: %v", err)
	}
	other := client.Create(factories.Workspace)

	conn := client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "example"
		c.Name = "primary"
		c.AuthType = models.AuthNoAuth
		c.Status = models.ConnectionActive
	})
	token := client.Create(factories.RuntimeToken, func(rt *models.RuntimeToken) { rt.WorkspaceID = ws.ID })
	created := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
	duration := 17
	input, output, policy := `{"hello":"world"}`, `{"result":"done"}`, `{"allowed":true,"checks":[{"source":"workspace policy","outcome":"allow_match"}]}`
	first := createRun(t, client, &models.Run{
		WorkspaceID: ws.ID, Provider: "example", Service: "example", Action: "example.echo",
		Kind: models.RunKindAction, Caller: models.CallerHTTP, Status: models.RunSuccess,
		CreatedAt: created, UpdatedAt: created, DurationMs: &duration,
		ConnectionID: &conn.ID, RuntimeTokenID: &token.ID,
		InputSummary: &input, OutputSummary: &output, Policy: &policy,
	})
	failedMessage := "policy_denied: action not allowed"
	failedPolicy := `{"allowed":false,"code":"action_not_allowed","checks":[{"source":"workspace policy","outcome":"block_match","rule":"example.*"}]}`
	second := createRun(t, client, &models.Run{
		WorkspaceID: ws.ID, Provider: "example", Service: "example", Action: "example.blocked",
		Kind: models.RunKindAction, Caller: models.CallerMCP, Status: models.RunFailed,
		CreatedAt: created.Add(time.Second), UpdatedAt: created.Add(time.Second),
		ErrorMessage: &failedMessage, Policy: &failedPolicy,
	})
	third := createRun(t, client, &models.Run{
		WorkspaceID: ws.ID, Provider: "gmail", Service: "gmail", Action: "gmail.send",
		Kind: models.RunKindAction, Caller: models.CallerWeb, Status: models.RunSuccess,
		CreatedAt: created.Add(2 * time.Second), UpdatedAt: created.Add(2 * time.Second),
	})
	createRun(t, client, &models.Run{
		WorkspaceID: other.ID, Provider: "example", Service: "example", Action: "example.echo",
		Kind: models.RunKindAction, Caller: models.CallerHTTP, Status: models.RunSuccess,
		CreatedAt: created.Add(3 * time.Second), UpdatedAt: created.Add(3 * time.Second),
	})

	browser := client.ActingAs(&user)
	var page consoleRunPage
	res := browser.GetJSON("/api/console/runs?limit=1")
	res.AssertStatus(200)
	if err := json.Unmarshal([]byte(res.Body), &page); err != nil {
		t.Fatalf("decode page 1: %v", err)
	}
	if len(page.Items) != 1 || page.Items[0].ID != strconv.FormatInt(third.ID, 10) || page.NextCursor == "" {
		t.Fatalf("page 1 = %s, want third run and cursor", res.Body)
	}
	var page2 consoleRunPage
	res = browser.GetJSON("/api/console/runs?limit=1&cursor=" + page.NextCursor)
	res.AssertStatus(200)
	if err := json.Unmarshal([]byte(res.Body), &page2); err != nil {
		t.Fatalf("decode page 2: %v", err)
	}
	if len(page2.Items) != 1 || page2.Items[0].ID != strconv.FormatInt(second.ID, 10) || page2.NextCursor == "" {
		t.Fatalf("page 2 = %s, want second run and cursor", res.Body)
	}
	if page2.Items[0].ErrorCode != "policy_denied" || !strings.Contains(string(page2.Items[0].Policy), "action_not_allowed") {
		t.Fatalf("failed run = %+v, want error code and policy checks", page2.Items[0])
	}
	var page3 consoleRunPage
	res = browser.GetJSON("/api/console/runs?limit=1&cursor=" + page2.NextCursor)
	res.AssertStatus(200)
	if err := json.Unmarshal([]byte(res.Body), &page3); err != nil {
		t.Fatalf("decode page 3: %v", err)
	}
	if len(page3.Items) != 1 || page3.Items[0].ID != strconv.FormatInt(first.ID, 10) || page3.NextCursor != "" {
		t.Fatalf("page 3 = %s, want first run and no cursor", res.Body)
	}

	filtered := browser.GetJSON("/api/console/runs?service=example&actionId=example.echo&caller=http&ok=true")
	filtered.AssertStatus(200)
	var matches consoleRunPage
	if err := json.Unmarshal([]byte(filtered.Body), &matches); err != nil {
		t.Fatalf("decode filtered: %v", err)
	}
	if len(matches.Items) != 1 || matches.Items[0].ID != strconv.FormatInt(first.ID, 10) {
		t.Fatalf("filtered = %s, want first run", filtered.Body)
	}
	if matches.Items[0].ConnectionName == nil || *matches.Items[0].ConnectionName != "primary" {
		t.Fatalf("connection name missing: %+v", matches.Items[0])
	}
	if matches.Items[0].RuntimeTokenID == nil || *matches.Items[0].RuntimeTokenID != token.ID {
		t.Fatalf("runtime token missing: %+v", matches.Items[0])
	}

	for _, bad := range []string{"limit=0", "limit=101", "caller=invalid", "ok=maybe", "cursor=invalid"} {
		browser.GetJSON("/api/console/runs?" + bad).AssertStatus(400)
	}

	chinese := browser.Get("/console/runs?locale=zh-TW").AssertOK().AssertInertia("console/Console")
	if !strings.Contains(chinese.Body, "工作區政策") {
		t.Fatal("zh-TW policy source translation is missing for real workspace policy checks")
	}

	// A member without runs.read cannot read Console run data.
	auditor := client.Create(factories.User)
	role := client.Create(factories.Role, func(r *models.Role) { r.WorkspaceID = ws.ID })
	connRead, err := model.Query[models.Permission]().WhereEq("key", models.PermissionConnectionsRead).First(client.Context())
	if err != nil {
		t.Fatalf("permission: %v", err)
	}
	if err := model.AttachTo(client.Context(), &role, "permissions", connRead.ID); err != nil {
		t.Fatalf("attach: %v", err)
	}
	if err := model.Create(client.Context(), &models.WorkspaceMember{WorkspaceID: ws.ID, UserID: auditor.ID, RoleID: role.ID}); err != nil {
		t.Fatalf("member: %v", err)
	}
	client.ActingAs(&auditor).GetJSON("/api/console/runs").AssertForbidden()
	client.ActingAs(&auditor).Get("/console/runs").AssertForbidden()
}
