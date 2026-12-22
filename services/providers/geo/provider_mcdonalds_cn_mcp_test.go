package geo

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestMcdonaldsCnMcpExecutor(t *testing.T) {
	t.Parallel()

	server := mcp.NewServer(&mcp.Implementation{Name: "fake-mcdonalds", Version: "1.0"}, nil)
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

	httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil))

	executor := NewMcdonaldsCnMcpExecutor()
	executor.client, executor.baseURL = httpServer.Client(), httpServer.URL

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "mcdonalds_cn_mcp.list_tools",
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("list_tools: %v", err)
	}
	tools := out.(map[string]any)["tools"].([]any)
	if len(tools) != 2 || tools[0].(map[string]any)["name"] != "echo" {
		t.Fatalf("tools = %#v", tools)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "mcdonalds_cn_mcp.call_tool",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"toolName": "echo", "arguments": map[string]any{"value": "hello"}},
	})
	if err != nil {
		t.Fatalf("call_tool: %v", err)
	}
	result := out.(map[string]any)["result"].(map[string]any)
	if result["echo"] != "hello" {
		t.Fatalf("result = %#v", result)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "mcdonalds_cn_mcp.call_tool",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"toolName": "fail"},
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "mcdonalds_cn_mcp.call_tool",
		Credentials: `{"apiKey":"secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "mcdonalds_cn_mcp.call_tool",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"toolName": "echo", "arguments": "nope"},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mcdonalds_cn_mcp.list_tools"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mcdonalds_cn_mcp.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
