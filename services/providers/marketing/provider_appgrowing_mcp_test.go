package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers/providertest"
)

func appgrowingMcpTestExecutor(t *testing.T, server *mcp.Server) *appgrowingMcpExecutor {
	t.Helper()

	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	httpServer := providertest.NewProviderTestServer(t, handler.ServeHTTP)
	executor := NewAppgrowingMcpExecutor()
	executor.client = httpServer.Client()
	executor.endpoint = httpServer.URL

	return executor
}

func appgrowingMcpTestServer() *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-appgrowing", Version: "1.0"}, nil)
	server.AddTool(
		&mcp.Tool{Name: "filterOptions", Description: "List filters.", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{StructuredContent: map[string]any{"purpose": []any{"game", "app"}}}, nil
		},
	)
	server.AddTool(
		&mcp.Tool{Name: "echo", Description: "Echo a value.", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var arguments map[string]any
			_ = json.Unmarshal(request.Params.Arguments, &arguments)

			return &mcp.CallToolResult{StructuredContent: map[string]any{"echo": arguments["value"]}}, nil
		},
	)
	server.AddTool(
		&mcp.Tool{Name: "fail", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "tool exploded"}}}, nil
		},
	)

	return server
}

func TestAppgrowingMcpListToolsAndCalls(t *testing.T) {
	t.Parallel()
	executor := appgrowingMcpTestExecutor(t, appgrowingMcpTestServer())

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "appgrowing_mcp.list_tools",
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("list_tools: %v", err)
	}
	tools := out.(map[string]any)["tools"].([]any)
	names := make(map[string]bool, len(tools))
	for _, tool := range tools {
		names[tool.(map[string]any)["name"].(string)] = true
	}
	if len(tools) != 3 || !names["filterOptions"] || !names["echo"] || !names["fail"] {
		t.Fatalf("tools = %#v", tools)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "appgrowing_mcp.filterOptions",
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("filterOptions: %v", err)
	}
	if result := out.(map[string]any)["result"].(map[string]any); len(result["purpose"].([]any)) != 2 {
		t.Fatalf("result = %#v", result)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "appgrowing_mcp.call_tool",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"toolName": "echo", "arguments": map[string]any{"value": "hello"}},
	})
	if err != nil {
		t.Fatalf("call_tool: %v", err)
	}
	if result := out.(map[string]any)["result"].(map[string]any); result["echo"] != "hello" {
		t.Fatalf("result = %#v", result)
	}
}

func TestAppgrowingMcpInputAndUpstreamErrors(t *testing.T) {
	t.Parallel()
	executor := appgrowingMcpTestExecutor(t, appgrowingMcpTestServer())

	for _, test := range []struct {
		name  string
		input map[string]any
		code  string
	}{
		{"tool error", map[string]any{"toolName": "fail"}, "provider_error"},
		{"missing tool name", map[string]any{}, "invalid_input"},
		{"non-object arguments", map[string]any{"toolName": "echo", "arguments": "nope"}, "invalid_input"},
		{"analysis length mismatch", nil, "invalid_input"},
	} {
		t.Run(test.name, func(t *testing.T) {
			action := "appgrowing_mcp.call_tool"
			input := test.input
			if test.name == "analysis length mismatch" {
				action = "appgrowing_mcp.creativeAIAnalysisData"
				input = map[string]any{"ids": []any{"r1", "r2"}, "format": []any{1}}
			}
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    action,
				Input:       input,
				Credentials: `{"apiKey":"secret"}`,
			})
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "appgrowing_mcp.unknown",
		Credentials: `{"apiKey":"secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAppgrowingMcpCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := appgrowingMcpTestExecutor(t, appgrowingMcpTestServer())

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "appgrowing_mcp.list_tools",
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
