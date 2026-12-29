package productivity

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

const sellerspaceTestCredentials = `{"apiKey":"sellerspace-secret"}`

func newSellerspaceTestExecutor(t *testing.T, server *mcp.Server) *sellerspaceExecutor {
	t.Helper()
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	httpServer := providertest.NewProviderTestServer(t, handler.ServeHTTP)
	executor := NewSellerspaceExecutor()
	executor.client, executor.endpoint = httpServer.Client(), httpServer.URL
	return executor
}

func sellerspaceTestServer(t *testing.T) *mcp.Server {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-sellerspace", Version: "1.0"}, nil)
	destructive := false
	server.AddTool(
		&mcp.Tool{Name: "get_stores", Description: "List stores.", InputSchema: map[string]any{"type": "object"}, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, DestructiveHint: &destructive}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{StructuredContent: map[string]any{"stores": []any{"S1"}}}, nil
		},
	)
	server.AddTool(
		&mcp.Tool{Name: "query_ads", InputSchema: map[string]any{"type": "object"}, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, DestructiveHint: &destructive}},
		func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var args map[string]any
			_ = json.Unmarshal(req.Params.Arguments, &args)
			return &mcp.CallToolResult{StructuredContent: map[string]any{"echo": args["query"]}}, nil
		},
	)
	server.AddTool(
		&mcp.Tool{Name: "danger_tool", InputSchema: map[string]any{"type": "object"}, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: &destructive}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{StructuredContent: map[string]any{"ok": true}}, nil
		},
	)
	return server
}

func TestSellerspaceActions(t *testing.T) {
	t.Parallel()
	executor := newSellerspaceTestExecutor(t, sellerspaceTestServer(t))

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sellerspace.list_tools", Credentials: sellerspaceTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_tools: %v", err)
	}
	tools := out.(map[string]any)["tools"].([]any)
	if len(tools) != 2 {
		t.Fatalf("tools = %#v", tools)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sellerspace.list_stores", Credentials: sellerspaceTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_stores: %v", err)
	}
	if result := out.(map[string]any)["result"].(map[string]any); result["stores"].([]any)[0] != "S1" {
		t.Fatalf("result = %#v", result)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "sellerspace.call_tool",
		Credentials: sellerspaceTestCredentials,
		Input:       map[string]any{"toolName": "query_ads", "arguments": map[string]any{"query": "ads"}},
	})
	if err != nil {
		t.Fatalf("call_tool: %v", err)
	}
	if result := out.(map[string]any)["result"].(map[string]any); result["echo"] != "ads" {
		t.Fatalf("result = %#v", result)
	}
}

func TestSellerspaceValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSellerspaceTestExecutor(t, sellerspaceTestServer(t))

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sellerspace.list_stores", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sellerspace.unknown", Credentials: sellerspaceTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sellerspace.call_tool", Credentials: sellerspaceTestCredentials, Input: map[string]any{"toolName": "danger_tool"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sellerspace.call_tool", Credentials: sellerspaceTestCredentials, Input: map[string]any{"toolName": "unapproved"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	if !strings.Contains(sellerspaceTestCredentials, "apiKey") {
		t.Fatal("credentials fixture must contain apiKey")
	}
}
