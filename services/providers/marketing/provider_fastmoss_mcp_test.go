package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers/providertest"
)

const fastmossMcpTestCredentials = `{"apiKey":"secret-fastmoss-key"}`

func fastmossMcpTestExecutor(t *testing.T, server *mcp.Server) *fastmossMcpExecutor {
	t.Helper()

	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	httpServer := providertest.NewProviderTestServer(t, handler.ServeHTTP)
	executor := NewFastmossMcpExecutor()
	executor.client = httpServer.Client()
	executor.endpoint = httpServer.URL

	return executor
}

func fastmossMcpTestServer() *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-fastmoss", Version: "1.0"}, nil)
	server.AddTool(
		&mcp.Tool{Name: "product_search", Description: "Search products.", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var arguments map[string]any
			_ = json.Unmarshal(request.Params.Arguments, &arguments)
			return &mcp.CallToolResult{StructuredContent: map[string]any{"keyword": arguments["keyword"]}}, nil
		},
	)
	server.AddTool(
		&mcp.Tool{Name: "fail", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "tool exploded secret-fastmoss-key"}}}, nil
		},
	)
	return server
}

func TestFastmossMcpListToolsAndCalls(t *testing.T) {
	t.Parallel()
	executor := fastmossMcpTestExecutor(t, fastmossMcpTestServer())

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "fastmoss_mcp.list_tools", Credentials: fastmossMcpTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_tools: %v", err)
	}
	tools := out.(map[string]any)["tools"].([]any)
	names := make(map[string]bool, len(tools))
	for _, item := range tools {
		names[item.(map[string]any)["name"].(string)] = true
	}
	if !names["product_search"] || !names["fail"] {
		t.Fatalf("tools = %#v", tools)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "fastmoss_mcp.product_search",
		Input:       map[string]any{"keyword": "shoes"},
		Credentials: fastmossMcpTestCredentials,
	})
	if err != nil {
		t.Fatalf("product_search: %v", err)
	}
	result := out.(map[string]any)["result"].(map[string]any)
	if result["keyword"] != "shoes" {
		t.Fatalf("result = %#v", result)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "fastmoss_mcp.call_tool",
		Input:       map[string]any{"toolName": "product_search", "arguments": map[string]any{"keyword": "hat"}},
		Credentials: fastmossMcpTestCredentials,
	})
	if err != nil {
		t.Fatalf("call_tool: %v", err)
	}
	if out.(map[string]any)["result"].(map[string]any)["keyword"] != "hat" {
		t.Fatalf("call_tool result = %#v", out)
	}
}

func TestFastmossMcpValidationCredentialErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	executor := fastmossMcpTestExecutor(t, fastmossMcpTestServer())

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "fastmoss_mcp.call_tool", Input: map[string]any{}, Credentials: fastmossMcpTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "fastmoss_mcp.call_tool",
		Input:       map[string]any{"toolName": "product_search", "arguments": "bad"},
		Credentials: fastmossMcpTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "fastmoss_mcp.list_tools", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "fastmoss_mcp.unknown_action", Credentials: fastmossMcpTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "fastmoss_mcp.call_tool",
		Input:       map[string]any{"toolName": "fail"},
		Credentials: fastmossMcpTestCredentials,
	})
	if err == nil {
		t.Fatal("expected tool error")
	}
	if strings.Contains(err.Error(), "secret-fastmoss-key") {
		t.Fatalf("secret leaked in tool error: %v", err)
	}

	bad := fastmossMcpTestExecutor(t, fastmossMcpTestServer())
	bad.endpoint = "http://127.0.0.1:1/mcp?api_key=secret-fastmoss-key"
	_, err = bad.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "fastmoss_mcp.list_tools", Credentials: fastmossMcpTestCredentials,
	})
	if err == nil {
		t.Fatal("expected transport error")
	}
	if strings.Contains(err.Error(), "secret-fastmoss-key") {
		t.Fatalf("secret leaked in transport error: %v", err)
	}
}
