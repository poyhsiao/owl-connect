package productivity

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers/providertest"
)

const wps_mcpTestCredentials = `{"apiKey":"test-secret"}`

func TestWpsMcpActions(t *testing.T) {
	t.Parallel()
	var gotAuthorization string
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-wps_mcp", Version: "1.0"}, nil)
	server.AddTool(&mcp.Tool{Name: "list_files", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{StructuredContent: map[string]any{"ok": true}}, nil
		})
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuthorization = r.Header.Get("Authorization")
		handler.ServeHTTP(w, r)
	}))
	defer httpServer.Close()

	executor := NewWpsMcpExecutor()
	executor.client, executor.endpoint = httpServer.Client(), httpServer.URL

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wps_mcp.list_tools", Credentials: wps_mcpTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_tools: %v", err)
	}
	if gotAuthorization != "Bearer test-secret" {
		t.Fatalf("authorization = %q", gotAuthorization)
	}
	tools := out.(map[string]any)["tools"].([]any)
	if len(tools) != 1 || tools[0].(map[string]any)["name"] != "list_files" {
		t.Fatalf("tools = %#v", tools)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wps_mcp.list_files", Credentials: wps_mcpTestCredentials, Input: map[string]any{"drive_id": "d1", "parent_id": "root"},
	})
	if err != nil {
		t.Fatalf("wps_mcp.list_files: %v", err)
	}
	if result := out.(map[string]any)["result"].(map[string]any); result["ok"] != true {
		t.Fatalf("result = %#v", result)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "wps_mcp.call_tool",
		Credentials: wps_mcpTestCredentials,
		Input:       map[string]any{"toolName": "list_files", "arguments": map[string]any{}},
	})
	if err != nil {
		t.Fatalf("call_tool: %v", err)
	}
	if result := out.(map[string]any)["result"].(map[string]any); result["ok"] != true {
		t.Fatalf("call_tool result = %#v", result)
	}

}

func TestWpsMcpValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := NewWpsMcpExecutor()

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wps_mcp.list_tools"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wps_mcp.call_tool", Credentials: wps_mcpTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wps_mcp.call_tool", Credentials: wps_mcpTestCredentials, Input: map[string]any{"toolName": "list_files", "arguments": "bad"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wps_mcp.unknown", Credentials: wps_mcpTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "test-secret upstream failure", http.StatusInternalServerError)
	}))
	defer upstream.Close()
	executor.client, executor.endpoint = upstream.Client(), upstream.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wps_mcp.list_tools", Credentials: wps_mcpTestCredentials})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
