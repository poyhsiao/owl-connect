package feature_test

import (
	"context"
	"io"
	"strings"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"app/database/factories"
	"app/models"
	"app/services"
	"app/tests"
)

// stdioTransports wires a server and client over pipes with the same
// newline-delimited JSON connection sdkmcp.StdioTransport uses, without
// taking over the test process's stdin/stdout.
func stdioTransports() (sdkmcp.Transport, sdkmcp.Transport) {
	clientToServerR, clientToServerW := io.Pipe()
	serverToClientR, serverToClientW := io.Pipe()
	server := &sdkmcp.IOTransport{Reader: clientToServerR, Writer: serverToClientW}
	client := &sdkmcp.IOTransport{Reader: serverToClientR, Writer: clientToServerW}

	return server, client
}

func mcpSession(t *testing.T) (*sdkmcp.ClientSession, *models.Workspace) {
	t.Helper()

	app := tests.New(t)
	ctx, cancel := context.WithCancel(app.Context())
	t.Cleanup(cancel)

	workspace := app.Create(factories.Workspace)
	_, plain, err := services.IssueRuntimeToken(app.Context(), workspace.ID, services.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	token, err := services.AuthenticateRuntimeToken(app.Context(), plain)
	if err != nil {
		t.Fatalf("authenticate token: %v", err)
	}
	app.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = workspace.ID
		c.Provider = "example"
		c.Name = "default"
		c.AuthType = models.AuthNoAuth
		c.Status = models.ConnectionActive
	})

	serverTransport, clientTransport := stdioTransports()
	server := services.NewMCPServer(services.DefaultRuntime(), services.DefaultCatalog(), token)
	go func() { _ = server.Run(ctx, serverTransport) }()

	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "stdio-test", Version: "0.1.0"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })

	return session, &workspace
}

// The stdio transport answers JSON-RPC requests for list_actions and
// execute_action.
func TestMCPStdioTransportListsAndExecutesActions(t *testing.T) {
	session, _ := mcpSession(t)
	ctx := context.Background()

	list, err := session.CallTool(ctx, &sdkmcp.CallToolParams{Name: "list_actions", Arguments: map[string]any{}})
	if err != nil {
		t.Fatalf("list_actions: %v", err)
	}
	if list.IsError || !toolContentContains(list, "example.echo") {
		t.Fatalf("list_actions = %+v, want example.echo", list)
	}

	execute, err := session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name: "execute_action",
		Arguments: map[string]any{
			"actionId":   "example.echo",
			"connection": "default",
			"input":      map[string]any{"hello": "world"},
		},
	})
	if err != nil {
		t.Fatalf("execute_action: %v", err)
	}
	if execute.IsError || !toolContentContains(execute, "world") {
		t.Fatalf("execute_action = %+v, want the echoed input", execute)
	}
}

func toolContentContains(result *sdkmcp.CallToolResult, want string) bool {
	for _, content := range result.Content {
		if text, ok := content.(*sdkmcp.TextContent); ok && strings.Contains(text.Text, want) {
			return true
		}
	}

	return false
}
