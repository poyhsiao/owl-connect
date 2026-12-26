package marketing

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

const xydc_mcpTestCredentials = `{"apiKey":"test-secret"}`

func TestXydcMcpActions(t *testing.T) {
	t.Parallel()
	var gotAuthorization string
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-xydc_mcp", Version: "1.0"}, nil)
	server.AddTool(&mcp.Tool{Name: "get_asin_info", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{StructuredContent: map[string]any{"ok": true}}, nil
		})
	server.AddResource(&mcp.Resource{URI: "xiyou://guides/category-insight-workflow-v2", Name: "guide"},
		func(_ context.Context, _ *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: "xiyou://guides/category-insight-workflow-v2", Text: "guide"}}}, nil
		})
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuthorization = r.Header.Get("Authorization")
		handler.ServeHTTP(w, r)
	}))
	defer httpServer.Close()

	executor := NewXydcMcpExecutor()
	executor.client, executor.endpoint = httpServer.Client(), httpServer.URL

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "xydc_mcp.list_tools", Credentials: xydc_mcpTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_tools: %v", err)
	}
	if gotAuthorization != "Bearer test-secret" {
		t.Fatalf("authorization = %q", gotAuthorization)
	}
	tools := out.(map[string]any)["tools"].([]any)
	if len(tools) != 1 || tools[0].(map[string]any)["name"] != "get_asin_info" {
		t.Fatalf("tools = %#v", tools)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "xydc_mcp.get_asin_info", Credentials: xydc_mcpTestCredentials, Input: map[string]any{"asins": []any{"B000000001"}, "country": "US"},
	})
	if err != nil {
		t.Fatalf("xydc_mcp.get_asin_info: %v", err)
	}
	if result := out.(map[string]any)["result"].(map[string]any); result["ok"] != true {
		t.Fatalf("result = %#v", result)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "xydc_mcp.call_tool",
		Credentials: xydc_mcpTestCredentials,
		Input:       map[string]any{"toolName": "get_asin_info", "arguments": map[string]any{}},
	})
	if err != nil {
		t.Fatalf("call_tool: %v", err)
	}
	if result := out.(map[string]any)["result"].(map[string]any); result["ok"] != true {
		t.Fatalf("call_tool result = %#v", result)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "xydc_mcp.read_category_insight_guide", Credentials: xydc_mcpTestCredentials,
	})
	if err != nil {
		t.Fatalf("read_category_insight_guide: %v", err)
	}
	if contents := out.(map[string]any)["contents"].([]any); len(contents) != 1 {
		t.Fatalf("contents = %#v", contents)
	}

}

func TestXydcMcpValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := NewXydcMcpExecutor()

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "xydc_mcp.list_tools"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "xydc_mcp.call_tool", Credentials: xydc_mcpTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "xydc_mcp.call_tool", Credentials: xydc_mcpTestCredentials, Input: map[string]any{"toolName": "get_asin_info", "arguments": "bad"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "xydc_mcp.unknown", Credentials: xydc_mcpTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "test-secret upstream failure", http.StatusInternalServerError)
	}))
	defer upstream.Close()
	executor.client, executor.endpoint = upstream.Client(), upstream.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "xydc_mcp.list_tools", Credentials: xydc_mcpTestCredentials})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
