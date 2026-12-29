package feature_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/database/factories"
	"app/models"
	"app/services/runtime"
	"app/tests"
)

func TestMCPToolsDiscoveryAndPolicyAwareFiltering(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	_, plain, err := runtime.IssueRuntimeToken(client.Context(), ws.ID, runtime.IssueRuntimeTokenInput{
		Name:           "agent",
		AllowedActions: []string{"example.*"},
	})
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

	tools := client.WithToken(plain).GetJSON("/mcp/tools")
	tools.AssertStatus(200)
	var payload struct {
		Tools []map[string]any `json:"tools"`
	}
	if err := json.Unmarshal([]byte(tools.Body), &payload); err != nil {
		t.Fatalf("decode tools: %v", err)
	}
	if len(payload.Tools) != 5 {
		t.Fatalf("/mcp/tools = %s, want 5 tools", tools.Body)
	}

	search := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"search_actions","arguments":{"query":"card_attachment_url","limit":10}}}`
	status, body := mcpPost(t, client, "/mcp", search, plain)
	if status != http.StatusOK || !strings.Contains(body, "action_not_allowed") || !strings.Contains(body, "trello.add_card_attachment_url") {
		t.Fatalf("search_actions status = %d, body = %s, want policy denial evidence on the action", status, body)
	}

	allowedSearch := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"search_actions","arguments":{"query":"echo"}}}`
	status, body = mcpPost(t, client, "/mcp", allowedSearch, plain)
	if status != http.StatusOK || !strings.Contains(body, "example.echo") {
		t.Fatalf("allowed search_actions = %d, %s", status, body)
	}

	apps := `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"list_apps","arguments":{"query":"example"}}}`
	status, body = mcpPost(t, client, "/mcp", apps, plain)
	if status != http.StatusOK || !strings.Contains(body, "example") {
		t.Fatalf("list_apps = %d, %s", status, body)
	}

	connections := `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"list_connections","arguments":{}}}`
	status, body = mcpPost(t, client, "/mcp", connections, plain)
	if status != http.StatusOK || !strings.Contains(body, "default") {
		t.Fatalf("list_connections = %d, %s", status, body)
	}

	guide := `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"get_action_guide","arguments":{"actionId":"trello.add_card_attachment_url"}}}`
	status, body = mcpPost(t, client, "/mcp", guide, plain)
	if status != http.StatusOK || !strings.Contains(body, "action_not_allowed") {
		t.Fatalf("get_action_guide = %d, %s, want policy denial", status, body)
	}
}
