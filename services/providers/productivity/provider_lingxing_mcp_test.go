package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers/providertest"
)

func lingxingMcpTestServer(t *testing.T, successFalse bool) *lingxingMcpExecutor {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-lingxing", Version: "1.0"}, nil)
	server.AddTool(
		&mcp.Tool{Name: "get_orders", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if successFalse {
				return &mcp.CallToolResult{StructuredContent: map[string]any{"success": false, "code": 102, "msg": "MCP Key无效或已失效，请检查x-mcp-key配置"}}, nil
			}
			return &mcp.CallToolResult{StructuredContent: map[string]any{"success": true, "orders": []any{"A1"}, "args": request.Params.Arguments}}, nil
		},
	)
	handler := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		if r.Header.Get("X-Mcp-Key") != "lingxing-secret" {
			return nil
		}
		return server
	}, nil)
	httpServer := providertest.NewProviderTestServer(t, handler.ServeHTTP)
	executor := NewLingxingMcpExecutor()
	executor.client = httpServer.Client()
	executor.endpoint = httpServer.URL

	return executor
}

func TestLingxingMcpCustomCredentialActions(t *testing.T) {
	t.Parallel()
	executor := lingxingMcpTestServer(t, false)
	credentials := `{"serverUrl":"https://openmcp.lingxing.com/mcp","mcpKey":"lingxing-secret"}`

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "lingxing_mcp.list_tools", Credentials: credentials})
	if err != nil {
		t.Fatalf("list_tools: %v", err)
	}
	tools := out.(map[string]any)["tools"].([]any)
	if len(tools) != 1 || tools[0].(map[string]any)["name"] != "get_orders" {
		t.Fatalf("tools = %#v", tools)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "lingxing_mcp.call_tool",
		Input:       map[string]any{"toolName": "get_orders", "arguments": map[string]any{"limit": 5}},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("call_tool: %v", err)
	}
	result := out.(map[string]any)["result"].(map[string]any)
	if result["args"].(map[string]any)["limit"] != float64(5) {
		t.Fatalf("call_tool result = %#v", result)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "lingxing_mcp.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, bad := range []string{
		"", "not-json", `{"serverUrl":"https://openmcp.lingxing.com/mcp"}`,
		`{"serverUrl":"https://evil.test/mcp","mcpKey":"lingxing-secret"}`,
		`{"serverUrl":"https://user:pw@openmcp.lingxing.com/mcp","mcpKey":"lingxing-secret"}`,
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "lingxing_mcp.list_tools", Credentials: bad})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestLingxingMcpEnvelopeErrorRedaction(t *testing.T) {
	t.Parallel()
	executor := lingxingMcpTestServer(t, true)
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "lingxing_mcp.call_tool",
		Input:       map[string]any{"toolName": "get_orders"},
		Credentials: `{"serverUrl":"https://openmcp.lingxing.com/mcp","mcpKey":"lingxing-secret"}`,
	})
	if err == nil || strings.Contains(err.Error(), "lingxing-secret") {
		t.Fatalf("envelope error/redaction failed: %v", err)
	}
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}
