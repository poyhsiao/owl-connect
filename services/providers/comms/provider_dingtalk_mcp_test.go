package comms

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const dingtalkMCPCredentials = `{"mcpUrl":"https://mcp-gw.dingtalk.com/mserver/ding-secret"}`

func TestDingtalkMCPExecutor(t *testing.T) {
	t.Parallel()
	server := providertest.NewMCPTestServer(t, map[string]providertest.MCPTestTool{
		"send_message": {Structured: map[string]any{"sent": true}},
	}, nil)
	executor := NewDingtalkMCPExecutor()
	executor.endpoint = server.URL
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "dingtalk_mcp.list_tools", Credentials: dingtalkMCPCredentials})
	if err != nil || len(out.(map[string]any)["tools"].([]any)) != 1 {
		t.Fatalf("list_tools = %#v, %v", out, err)
	}
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "dingtalk_mcp.call_tool", Credentials: dingtalkMCPCredentials,
		Input: map[string]any{"toolName": "send_message", "arguments": map[string]any{"text": "hi"}},
	})
	if err != nil || out.(map[string]any)["result"].(map[string]any)["sent"] != true {
		t.Fatalf("call_tool = %#v, %v", out, err)
	}
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "dingtalk_mcp.call_tool", Credentials: dingtalkMCPCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "dingtalk_mcp.list_tools"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "dingtalk_mcp.unknown", Credentials: dingtalkMCPCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}

func TestDingtalkMCPUpstreamError(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "ding-secret failed", http.StatusBadGateway)
	})
	executor := NewDingtalkMCPExecutor()
	executor.endpoint = server.URL
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "dingtalk_mcp.list_tools", Credentials: dingtalkMCPCredentials})
	if err == nil || strings.Contains(err.Error(), "ding-secret") {
		t.Fatalf("error = %v", err)
	}
}
