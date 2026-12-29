package feature_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"app/database/factories"
	"app/models"
	"app/services/runtime"
	"app/tests"

	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
)

func mcpPost(t *testing.T, client *laraveltest.Client, path, body, token string) (int, string) {
	t.Helper()

	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	res := client.Do(req)

	return res.Status, res.Body
}

func TestMCPToolsListAndGetActionGuide(t *testing.T) {
	client := tests.New(t)

	ws := client.Create(factories.Workspace)
	_, plain, err := runtime.IssueRuntimeToken(client.Context(), ws.ID, runtime.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}

	status, body := mcpPost(t, client, "/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, plain)
	if status != http.StatusOK {
		t.Fatalf("tools/list status = %d, body = %s", status, body)
	}
	for _, name := range []string{"list_apps", "list_connections", "search_actions", "get_action_guide", "execute_action"} {
		if !strings.Contains(body, name) {
			t.Fatalf("tools/list body = %s, want %s", body, name)
		}
	}

	status, body = mcpPost(t, client, "/mcp", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"get_action_guide","arguments":{"actionId":"example.echo"}}}`, plain)
	if status != http.StatusOK || !strings.Contains(body, "example.echo") {
		t.Fatalf("get_action_guide status = %d, body = %s", status, body)
	}
}

func TestMCPExecuteActionUsesRuntimeToken(t *testing.T) {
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

	call := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"execute_action","arguments":{"actionId":"example.echo","connection":"default","input":{"hello":"world"}}}}`
	status, body := mcpPost(t, client, "/mcp?token="+plain, call, "")
	if status != http.StatusOK || !strings.Contains(body, "world") {
		t.Fatalf("execute_action status = %d, body = %s", status, body)
	}

	runs, err := model.Query[models.Run]().WhereEq("workspace_id", ws.ID).Get(client.Context())
	if err != nil {
		t.Fatalf("runs: %v", err)
	}
	if len(runs) != 1 || runs[0].Caller != models.CallerMCP {
		t.Fatalf("runs = %+v, want one mcp run", runs)
	}
}

func TestMCPRejectsToolCallWithoutToken(t *testing.T) {
	client := tests.New(t)

	call := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"execute_action","arguments":{"actionId":"example.echo"}}}`
	status, body := mcpPost(t, client, "/mcp", call, "")
	if status != http.StatusOK {
		t.Fatalf("status = %d, body = %s", status, body)
	}
	if !strings.Contains(body, "Runtime Token") {
		t.Fatalf("body = %s, want token error", body)
	}
}
