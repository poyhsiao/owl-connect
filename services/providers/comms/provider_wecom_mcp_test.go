package comms

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestWeComMCPActions(t *testing.T) {
	t.Parallel()

	mcpServer := mcp.NewServer(&mcp.Implementation{Name: "fake-wecom", Version: "1.0"}, nil)
	destructive := true
	mcpServer.AddTool(&mcp.Tool{
		Name:        "send_message",
		Description: "Send a WeCom message",
		Annotations: &mcp.ToolAnnotations{Title: "Send", DestructiveHint: &destructive},
		InputSchema: map[string]any{"type": "object"},
	}, func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var args map[string]any
		_ = json.Unmarshal(request.Params.Arguments, &args)
		return &mcp.CallToolResult{StructuredContent: map[string]any{"sent": args["text"]}}, nil
	})
	mcpServer.AddTool(&mcp.Tool{
		Name:        "list_departments",
		InputSchema: map[string]any{"type": "object"},
	}, func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "departments"}}}, nil
	})
	httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return mcpServer }, nil))
	defer httpServer.Close()

	executor := &wecomMCPExecutor{client: httpServer.Client(), testEndpoint: true}
	credential := `{"mcpUrl":"` + httpServer.URL + `/mcp"}`

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wecom_mcp.list_tools", Credentials: credential,
	})
	if err != nil {
		t.Fatalf("list_tools: %v", err)
	}
	tools := out.(map[string]any)["tools"].([]map[string]any)
	names := map[string]bool{}
	for _, tool := range tools {
		names[tool["name"].(string)] = true
	}
	if len(tools) != 2 || !names["send_message"] || !names["list_departments"] {
		t.Fatalf("tools = %#v", tools)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wecom_mcp.call_tool", Credentials: credential,
		Input: map[string]any{"toolName": "send_message", "arguments": map[string]any{"text": "hello"}},
	})
	if err != nil || out.(map[string]any)["result"].(map[string]any)["sent"] != "hello" {
		t.Fatalf("call_tool = %#v, %v", out, err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wecom_mcp.call_tool", Credentials: credential,
		Input: map[string]any{"toolName": "list_departments"},
	})
	if err != nil || out.(map[string]any)["result"] == nil {
		t.Fatalf("call_tool text = %#v, %v", out, err)
	}
}

func TestWeComMCPErrors(t *testing.T) {
	t.Parallel()

	executor := NewWeComMCPExecutor()
	cases := []string{
		``,
		`not-json`,
		`{}`,
		`{"mcpUrl":"https://evil.example.com/mcp"}`,
		`{"mcpUrl":"http://qyapi.weixin.qq.com/mcp"}`,
		`{"mcpUrl":"https://user:pass@qyapi.weixin.qq.com/mcp"}`,
	}
	for _, credential := range cases {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "wecom_mcp.list_tools", Credentials: credential,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", 422)
	}
	urlErr := &wecomMCPExecutor{client: http.DefaultClient, testEndpoint: true}
	_, err := urlErr.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wecom_mcp.call_tool", Credentials: `{"mcpUrl":"https://qyapi.weixin.qq.com/secret-token"}`,
		Input: map[string]any{"toolName": "send_message"},
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "secret-token") {
		t.Fatalf("credential leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wecom_mcp.call_tool", Credentials: `{"mcpUrl":"https://qyapi.weixin.qq.com/mcp"}`,
		Input: map[string]any{"arguments": "nope"},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wecom_mcp.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
