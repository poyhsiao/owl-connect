// BDD console-i18n.feature scenarios 15-17: Console actions browsing, detail and debug runner.
package feature_test

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"app/database/factories"
	"app/models"
	"app/services/workspace"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

type consoleActionSummary struct {
	ID                  string   `json:"id"`
	Service             string   `json:"service"`
	ProviderName        string   `json:"providerName"`
	Name                string   `json:"name"`
	Description         string   `json:"description"`
	OperationType       string   `json:"operationType"`
	RequiredScopes      []string `json:"requiredScopes"`
	ProviderPermissions []string `json:"providerPermissions"`
	Execution           struct {
		LocallyExecutable bool `json:"locallyExecutable"`
		NoAuthRunnable    bool `json:"noAuthRunnable"`
	} `json:"execution"`
}

type consoleActionPage struct {
	Actions        []consoleActionSummary `json:"actions"`
	ServiceOptions []struct {
		Service     string `json:"service"`
		DisplayName string `json:"displayName"`
		Count       int    `json:"count"`
	} `json:"serviceOptions"`
	Connections []struct {
		ID       int64  `json:"id"`
		Provider string `json:"provider"`
		Name     string `json:"name"`
		AuthType string `json:"authType"`
		Status   string `json:"status"`
	} `json:"connections"`
	Filters struct {
		Q       string `json:"q"`
		Service string `json:"service"`
		Page    int    `json:"page"`
		Limit   int    `json:"limit"`
	} `json:"filters"`
	Total   int  `json:"total"`
	HasMore bool `json:"hasMore"`
}

func TestConsoleActionsSearchFilterAndPagination(t *testing.T) {
	client, _, user := consoleProvisionedWorkspace(t)
	browser := client.ActingAs(&user)

	page := browser.Get("/console/actions?q=example.echo&service=example&limit=2&page=1").
		AssertOK().AssertInertia("console/Console")
	data := inertiaData(t, page.Body)
	var initial consoleActionPage
	if err := json.Unmarshal(data["actions"], &initial.Actions); err != nil {
		t.Fatalf("decode console actions prop: %v", err)
	}
	if len(initial.Actions) != 1 || initial.Actions[0].ID != "example.echo" {
		t.Fatalf("console actions prop = %+v, want example.echo", initial.Actions)
	}
	if _, ok := data["serviceOptions"]; !ok {
		t.Fatal("console actions page is missing serviceOptions prop")
	}
	var total int
	if err := json.Unmarshal(data["total"], &total); err != nil || total != 1 {
		t.Fatalf("total prop = %v (err=%v), want 1", total, err)
	}

	search := browser.GetJSON("/api/console/actions?q=example.echo")
	search.AssertOK()
	var found consoleActionPage
	if err := json.Unmarshal([]byte(search.Body), &found); err != nil {
		t.Fatalf("decode search response: %v", err)
	}
	if found.Total != 1 || len(found.Actions) != 1 || found.Actions[0].ID != "example.echo" {
		t.Fatalf("search result = %+v, want only example.echo", found)
	}
	if found.Actions[0].Service != "example" || !found.Actions[0].Execution.NoAuthRunnable || !found.Actions[0].Execution.LocallyExecutable {
		t.Fatalf("example.echo summary = %+v, want local no_auth action", found.Actions[0])
	}

	first := browser.GetJSON("/api/console/actions?service=mail&limit=2&page=1")
	first.AssertOK()
	var p1 consoleActionPage
	if err := json.Unmarshal([]byte(first.Body), &p1); err != nil {
		t.Fatalf("decode first page: %v", err)
	}
	second := browser.GetJSON("/api/console/actions?service=mail&limit=2&page=2")
	second.AssertOK()
	var p2 consoleActionPage
	if err := json.Unmarshal([]byte(second.Body), &p2); err != nil {
		t.Fatalf("decode second page: %v", err)
	}
	if len(p1.Actions) != 2 || len(p2.Actions) != 2 || !p1.HasMore {
		t.Fatalf("pages = %d/%d hasMore=%v, want 2/2 true", len(p1.Actions), len(p2.Actions), p1.HasMore)
	}
	if p1.Actions[0].ID == p2.Actions[0].ID {
		t.Fatalf("page 2 repeats page 1: %s", p1.Actions[0].ID)
	}
	for _, action := range append(p1.Actions, p2.Actions...) {
		if action.Service != "mail" {
			t.Fatalf("provider filter leaked service %s", action.Service)
		}
	}

	huge := browser.GetJSON("/api/console/actions?service=mail&limit=2&page=9223372036854775807")
	huge.AssertOK()
	var empty consoleActionPage
	if err := json.Unmarshal([]byte(huge.Body), &empty); err != nil {
		t.Fatalf("decode huge page: %v", err)
	}
	if len(empty.Actions) != 0 || empty.HasMore {
		t.Fatalf("huge page = %+v, want empty and hasMore=false", empty)
	}

	utf8 := browser.GetJSON("/api/console/actions?q=" + url.QueryEscape(strings.Repeat("動", 300)))
	utf8.AssertOK()
	var unicodePage consoleActionPage
	if err := json.Unmarshal([]byte(utf8.Body), &unicodePage); err != nil {
		t.Fatalf("decode long unicode query: %v", err)
	}
	if unicodePage.Filters.Q != strings.Repeat("動", 256) {
		t.Fatalf("unicode query truncated to %d runes, want 256", len([]rune(unicodePage.Filters.Q)))
	}
}

func TestConsoleActionsRespectWorkspaceEnabledProvidersAndConnections(t *testing.T) {
	client, ws, user := consoleProvisionedWorkspace(t)
	browser := client.ActingAs(&user)
	other := client.Create(factories.User)
	otherWS, err := workspace.ProvisionPersonalWorkspace(client.Context(), &other)
	if err != nil {
		t.Fatalf("provision other workspace: %v", err)
	}

	err = model.Create(client.Context(), &models.Connection{
		WorkspaceID: otherWS.ID,
		Provider:    "example",
		Name:        "other-secret",
		AuthType:    models.AuthAPIKey,
		Status:      models.ConnectionActive,
	})
	if err != nil {
		t.Fatalf("create other workspace connection: %v", err)
	}
	err = model.Create(client.Context(), &models.Connection{
		WorkspaceID: ws.ID,
		Provider:    "example",
		Name:        "mine",
		AuthType:    models.AuthAPIKey,
		Status:      models.ConnectionActive,
	})
	if err != nil {
		t.Fatalf("create workspace connection: %v", err)
	}
	err = model.Create(client.Context(), &models.ProviderPreference{
		WorkspaceID: ws.ID,
		Service:     "mail",
		Enabled:     false,
	})
	if err != nil {
		t.Fatalf("disable mail: %v", err)
	}

	resp := browser.GetJSON("/api/console/actions")
	resp.AssertOK()
	var page consoleActionPage
	if err := json.Unmarshal([]byte(resp.Body), &page); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(page.Connections) != 1 || page.Connections[0].Name != "mine" {
		t.Fatalf("connections = %+v, want only workspace connection mine", page.Connections)
	}
	for _, action := range page.Actions {
		if action.Service == "mail" {
			t.Fatal("disabled provider action appeared in console actions")
		}
	}
	for _, option := range page.ServiceOptions {
		if option.Service == "mail" {
			t.Fatal("disabled provider appeared in console service options")
		}
	}

	disabled := browser.GetJSON("/api/console/actions?service=mail")
	disabled.AssertOK()
	var empty consoleActionPage
	if err := json.Unmarshal([]byte(disabled.Body), &empty); err != nil {
		t.Fatalf("decode disabled response: %v", err)
	}
	if empty.Total != 0 || len(empty.Actions) != 0 {
		t.Fatalf("disabled provider returned %d actions", empty.Total)
	}
}

func TestConsoleActionDetailExposesSchemaParametersAndAgentMarkdown(t *testing.T) {
	client, ws, user := consoleProvisionedWorkspace(t)
	browser := client.ActingAs(&user)
	if err := model.Create(client.Context(), &models.Connection{
		WorkspaceID: ws.ID,
		Provider:    "mail",
		Name:        "team-mail",
		AuthType:    models.AuthAPIKey,
		Status:      models.ConnectionActive,
	}); err != nil {
		t.Fatalf("create connection: %v", err)
	}

	resp := browser.GetJSON("/api/console/actions/mail.send_email")
	resp.AssertOK()
	var detail struct {
		Action struct {
			ID          string         `json:"id"`
			Service     string         `json:"service"`
			Name        string         `json:"name"`
			InputSchema map[string]any `json:"inputSchema"`
		} `json:"action"`
		ProviderName  string `json:"providerName"`
		AgentMdURL    string `json:"agentMdUrl"`
		AgentMdAPIURL string `json:"agentMdApiUrl"`
		Execution     struct {
			LocallyExecutable bool `json:"locallyExecutable"`
			NoAuthRunnable    bool `json:"noAuthRunnable"`
		} `json:"execution"`
		Connections []struct {
			Name string `json:"name"`
		} `json:"connections"`
	}
	if err := json.Unmarshal([]byte(resp.Body), &detail); err != nil {
		t.Fatalf("decode action detail: %v", err)
	}
	if detail.Action.ID != "mail.send_email" || detail.Action.Service != "mail" {
		t.Fatalf("detail action = %+v", detail.Action)
	}
	properties, _ := detail.Action.InputSchema["properties"].(map[string]any)
	if len(properties) == 0 {
		t.Fatalf("action detail missing input schema properties: %+v", detail.Action.InputSchema)
	}
	if detail.AgentMdURL != "/console/actions/mail.send_email/agent.md" {
		t.Fatalf("agentMdUrl = %q", detail.AgentMdURL)
	}
	if detail.AgentMdAPIURL != "/api/actions/mail.send_email/agent.md" {
		t.Fatalf("agentMdApiUrl = %q", detail.AgentMdAPIURL)
	}
	if len(detail.Connections) != 1 || detail.Connections[0].Name != "team-mail" {
		t.Fatalf("detail connections = %+v, want team-mail", detail.Connections)
	}

	guide := browser.Get("/console/actions/mail.send_email/agent.md").AssertOK()
	if !strings.Contains(guide.Body, "mail.send_email") || !strings.Contains(guide.Body, "/v1/actions/mail.send_email") {
		t.Fatalf("agent.md missing action contract: %.300s", guide.Body)
	}

	browser.GetJSON("/api/console/actions/no.such.action").AssertStatus(404)
	browser.Get("/console/actions/no.such.action/agent.md").AssertStatus(404)
}

func TestConsoleDebugRunnerExecutesActionInWorkspace(t *testing.T) {
	client, ws, user := consoleProvisionedWorkspace(t)
	browser := client.ActingAs(&user)

	resp := browser.PostJSON("/api/console/actions/example.echo/debug", map[string]any{
		"workspaceId": ws.ID,
		"input":       map[string]any{"message": "hello"},
	})
	resp.AssertOK()
	var out struct {
		Echo       map[string]any `json:"echo"`
		Action     string         `json:"action"`
		Connection string         `json:"connection"`
	}
	if err := json.Unmarshal([]byte(resp.Body), &out); err != nil {
		t.Fatalf("decode debug result: %v", err)
	}
	if out.Action != "example.echo" || out.Echo["message"] != "hello" {
		t.Fatalf("debug result = %+v, want echoed input", out)
	}

	run, err := model.Query[models.Run]().Scope(models.RunForWorkspace(ws.ID)).First(client.Context())
	if err != nil {
		t.Fatalf("load audit run: %v", err)
	}
	if run.Caller != models.CallerWeb || run.Action != "example.echo" {
		t.Fatalf("audit run caller=%q action=%q, want web/example.echo", run.Caller, run.Action)
	}
}

func TestConsoleDebugRunnerEnforcesPolicyAndWorkspaceConnections(t *testing.T) {
	client, ws, user := consoleProvisionedWorkspace(t)
	browser := client.ActingAs(&user)
	other := client.Create(factories.User)
	otherWS, err := workspace.ProvisionPersonalWorkspace(client.Context(), &other)
	if err != nil {
		t.Fatalf("provision other workspace: %v", err)
	}
	if err := model.Create(client.Context(), &models.Connection{
		WorkspaceID: otherWS.ID,
		Provider:    "example",
		Name:        "foreign",
		AuthType:    models.AuthAPIKey,
		Status:      models.ConnectionActive,
	}); err != nil {
		t.Fatalf("create foreign connection: %v", err)
	}

	foreign := browser.PostJSON("/api/console/actions/example.echo/debug", map[string]any{
		"workspaceId":    ws.ID,
		"connectionName": "foreign",
		"input":          map[string]any{},
	})
	foreign.AssertStatus(404)
	if !strings.Contains(foreign.Body, "connection_not_found") {
		t.Fatalf("foreign connection response = %s, want connection_not_found", foreign.Body)
	}

	if err := model.Create(client.Context(), &models.RuntimePolicy{
		WorkspaceID:    ws.ID,
		BlockedActions: db.JSON[[]string]{V: []string{"example.echo"}},
	}); err != nil {
		t.Fatalf("block action: %v", err)
	}
	blocked := browser.PostJSON("/api/console/actions/example.echo/debug", map[string]any{
		"workspaceId": ws.ID,
		"input":       map[string]any{},
	})
	blocked.AssertStatus(403)
	if !strings.Contains(blocked.Body, "policy_denied") || !strings.Contains(blocked.Body, "workspace policy") {
		t.Fatalf("policy response = %s, want policy_denied from workspace policy", blocked.Body)
	}

	browser.GetJSON("/api/console/actions/no.such.action").AssertStatus(404)
}

func TestConsoleDebugRunnerRequiresConnectionsWrite(t *testing.T) {
	client, ws, _ := consoleProvisionedWorkspace(t)
	reader := client.Create(factories.User)
	memberWithRole(t, client, ws.ID, reader.ID, []string{models.PermissionConnectionsRead})
	browser := client.ActingAs(&reader)

	browser.GetJSON("/api/console/actions/example.echo").AssertOK()
	browser.PostJSON("/api/console/actions/example.echo/debug", map[string]any{
		"workspaceId": ws.ID,
		"input":       map[string]any{},
	}).AssertForbidden()
}

func TestConsoleDebugRunnerRejectsWorkspaceMismatch(t *testing.T) {
	client, ws, user := consoleProvisionedWorkspace(t)
	browser := client.ActingAs(&user)

	mismatch := browser.PostJSON("/api/console/actions/example.echo/debug", map[string]any{
		"workspaceId": ws.ID + 1,
		"input":       map[string]any{},
	})
	mismatch.AssertStatus(409)
	if !strings.Contains(mismatch.Body, "workspace_mismatch") {
		t.Fatalf("mismatch response = %s, want workspace_mismatch", mismatch.Body)
	}

	missing := browser.PostJSON("/api/console/actions/example.echo/debug", map[string]any{
		"input": map[string]any{},
	})
	missing.AssertStatus(409)
	if !strings.Contains(missing.Body, "workspace_mismatch") {
		t.Fatalf("missing workspace response = %s, want workspace_mismatch", missing.Body)
	}

	runCount, err := model.Query[models.Run]().Scope(models.RunForWorkspace(ws.ID)).Count(client.Context())
	if err != nil {
		t.Fatalf("count runs: %v", err)
	}
	if runCount != 0 {
		t.Fatalf("rejected debug requests recorded %d runs", runCount)
	}
}
