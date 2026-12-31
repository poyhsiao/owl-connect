package feature_test

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"app/database/factories"
	"app/models"
	"app/services/runtime"
	"app/tests"

	"go.laravel.com/model"
)

// BDD connection-lifecycle.feature: a provider that accepts no_auth is
// callable without a stored Connection row; the connection is virtual and
// ignores the Runtime Token's connection allowlist.
func TestNoAuthProviderRunsWithoutStoredConnection(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	_, plain, err := runtime.IssueRuntimeToken(client.Context(), ws.ID, runtime.IssueRuntimeTokenInput{
		Name:               "agent",
		AllowedConnections: []string{"allowed-only"},
	})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}

	resp := client.WithToken(plain).PostJSON("/v1/actions/example.echo", map[string]any{
		"input": map[string]any{"hello": "world"},
	})
	resp.AssertStatus(200)
	if !strings.Contains(resp.Body, "world") {
		t.Fatalf("body = %s, want the echo result", resp.Body)
	}

	runs, err := model.Query[models.Run]().WhereEq("workspace_id", ws.ID).Get(client.Context())
	if err != nil {
		t.Fatalf("runs: %v", err)
	}
	if len(runs) != 1 || runs[0].Status != models.RunSuccess {
		t.Fatalf("runs = %+v, want one successful run", runs)
	}
	if runs[0].ConnectionID != nil {
		t.Fatalf("run connection id = %d, want nil for a virtual no_auth connection", *runs[0].ConnectionID)
	}

	apps := client.WithToken(plain).GetJSON("/v1/apps?service=example")
	apps.AssertStatus(200)
	var listed []map[string]any
	if err := json.Unmarshal([]byte(apps.Body), &listed); err != nil {
		t.Fatalf("decode apps: %v", err)
	}
	found := false
	for _, app := range listed {
		if app["service"] == "example" && app["authType"] == "no_auth" {
			found = true
			if app["virtual"] != true || app["id"] != "example:default" || app["alias"] != "default" || app["isDefault"] != true {
				t.Fatalf("virtual app = %v, want id example:default, alias default, virtual and default true", app)
			}
		}
	}
	if !found {
		t.Fatalf("apps = %s, want a virtual no_auth connection for example", apps.Body)
	}

	connections := client.WithToken(plain).GetJSON("/v1/connections")
	connections.AssertStatus(200)
	if !strings.Contains(connections.Body, `"id":"example:default"`) || !strings.Contains(connections.Body, `"virtual":true`) {
		t.Fatalf("connections = %s, want the virtual no_auth connection", connections.Body)
	}
}

// A stored connection for a provider replaces its virtual no_auth entry.
func TestStoredConnectionHidesVirtualNoAuthEntry(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	_, plain, err := runtime.IssueRuntimeToken(client.Context(), ws.ID, runtime.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "example"
		c.Name = "default"
		c.AuthType = models.AuthNoAuth
		c.Status = models.ConnectionActive
	})

	connections := client.WithToken(plain).GetJSON("/v1/connections?status=active")
	connections.AssertStatus(200)
	var listed []map[string]any
	if err := json.Unmarshal([]byte(connections.Body), &listed); err != nil {
		t.Fatalf("decode connections: %v", err)
	}
	example := 0
	for _, app := range listed {
		if app["service"] != "example" {
			continue
		}
		example++
		if app["virtual"] == true {
			t.Fatalf("connections = %s, want only the stored example connection", connections.Body)
		}
	}
	if example != 1 {
		t.Fatalf("example connections = %d, want the single stored connection", example)
	}
}

// MCP lists the same virtual no_auth connection as the HTTP API.
func TestMCPListsVirtualNoAuthConnection(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	_, plain, err := runtime.IssueRuntimeToken(client.Context(), ws.ID, runtime.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}

	status, body := mcpPost(t, client, "/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_connections","arguments":{"service":"example"}}}`, plain)
	if status != 200 || !strings.Contains(body, `example:default`) || !strings.Contains(body, `"virtual":true`) {
		t.Fatalf("list_connections status = %d, body = %s", status, body)
	}

	status, body = mcpPost(t, client, "/mcp", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_apps","arguments":{"query":"example"}}}`, plain)
	if status != 200 || !strings.Contains(body, `example:default`) {
		t.Fatalf("list_apps status = %d, body = %s", status, body)
	}
}

// The Console accepts connecting a no_auth provider without a credential and
// stores no connection or request row.
func TestConsoleConnectNoAuthProviderIsAccepted(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ws := client.Create(factories.Workspace)
	owner := client.Create(factories.User)
	memberWithRole(t, client, ws.ID, owner.ID, allPermissions(t, client))
	browser := client.ActingAs(&owner)

	response := browser.WithoutRedirects().From("/console/connections").Post("/console/connections/requests", url.Values{
		"provider": {"example"},
		"name":     {"default"},
	})
	response.AssertRedirect("/console/connections")

	count, err := model.Query[models.Connection]().WhereEq("workspace_id", ws.ID).Count(client.Context())
	if err != nil {
		t.Fatalf("count connections: %v", err)
	}
	if count != 0 {
		t.Fatalf("connections = %d, want no stored row for a virtual no_auth connection", count)
	}
}
