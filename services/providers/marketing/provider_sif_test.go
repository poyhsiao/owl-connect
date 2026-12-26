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

const sifTestCredentials = `{"apiKey":"sif-secret"}`

func newSifTestExecutor(t *testing.T, server *mcp.Server) *sifExecutor {
	t.Helper()
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	httpServer := providertest.NewProviderTestServer(t, handler.ServeHTTP)
	executor := NewSifExecutor()
	executor.client, executor.endpoint = httpServer.Client(), httpServer.URL
	return executor
}

func sifTestServer() *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-sif", Version: "1.0"}, nil)
	server.AddTool(
		&mcp.Tool{Name: "ping", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{StructuredContent: map[string]any{"ok": true}}, nil
		},
	)
	server.AddTool(
		&mcp.Tool{Name: "market_get_keyword_demand", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var arguments map[string]any
			_ = json.Unmarshal(request.Params.Arguments, &arguments)
			return &mcp.CallToolResult{StructuredContent: map[string]any{"keywords": arguments["keywords"]}}, nil
		},
	)
	server.AddTool(
		&mcp.Tool{Name: "fail", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "failed with sif-secret"}}}, nil
		},
	)
	return server
}

func TestSifActions(t *testing.T) {
	t.Parallel()
	executor := newSifTestExecutor(t, sifTestServer())

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sif.list_tools", Credentials: sifTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_tools: %v", err)
	}
	tools := out.(map[string]any)["tools"].([]any)
	if len(tools) != 2 {
		t.Fatalf("tools = %#v", tools)
	}
	for _, item := range tools {
		if item.(map[string]any)["name"] == "ping" {
			t.Fatal("control tool ping should be filtered out")
		}
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "sif.market_get_keyword_demand",
		Input:       map[string]any{"keywords": []any{"shoes"}},
		Credentials: sifTestCredentials,
	})
	if err != nil {
		t.Fatalf("market_get_keyword_demand: %v", err)
	}
	if out.(map[string]any)["result"].(map[string]any)["keywords"] == nil {
		t.Fatalf("result = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "sif.call_tool",
		Input:       map[string]any{"toolName": "market_get_keyword_demand", "arguments": map[string]any{"keywords": []any{"hat"}}},
		Credentials: sifTestCredentials,
	})
	if err != nil {
		t.Fatalf("call_tool: %v", err)
	}
	if out.(map[string]any)["result"].(map[string]any)["keywords"] == nil {
		t.Fatalf("call_tool result = %#v", out)
	}
}

func TestSifValidationCredentialAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSifTestExecutor(t, sifTestServer())

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sif.call_tool", Input: map[string]any{}, Credentials: sifTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sif.call_tool", Input: map[string]any{"toolName": "x", "arguments": "bad"}, Credentials: sifTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sif.list_tools", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sif.unknown", Credentials: sifTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sif.call_tool", Input: map[string]any{"toolName": "fail"}, Credentials: sifTestCredentials,
	})
	if err == nil || strings.Contains(err.Error(), "sif-secret") {
		t.Fatalf("expected redacted tool error, got %v", err)
	}
}
