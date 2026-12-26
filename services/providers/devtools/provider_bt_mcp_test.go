package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const btMCPCredentials = `{"serverUrl":"https://127.0.0.1:8765/mcp","authorizationToken":"bt-secret-token"}`

func newBtMCPTestExecutor(t *testing.T, handler http.HandlerFunc) *btMCPExecutor {
	t.Helper()
	executor := NewBtMCPExecutor()
	executor.endpoint = handlerServerURL(t, handler)
	return executor
}

func handlerServerURL(t *testing.T, handler http.HandlerFunc) string {
	t.Helper()
	return providertest.NewProviderTestServer(t, handler).URL
}

func TestBtMCPExecutor(t *testing.T) {
	t.Parallel()
	var auth string
	server := providertest.NewMCPTestServer(t, map[string]providertest.MCPTestTool{
		"status": {Structured: map[string]any{"ok": true}},
	}, func(_ http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("authorization")
	})
	executor := NewBtMCPExecutor()
	executor.endpoint = server.URL
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "bt_mcp.list_tools", Credentials: btMCPCredentials})
	if err != nil || len(out.(map[string]any)["tools"].([]any)) != 1 {
		t.Fatalf("list_tools = %#v, %v", out, err)
	}
	if auth != "Bearer bt-secret-token" {
		t.Fatalf("authorization = %q", auth)
	}
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "bt_mcp.call_tool", Credentials: btMCPCredentials,
		Input: map[string]any{"toolName": "status", "arguments": map[string]any{"x": 1}},
	})
	if err != nil || out.(map[string]any)["result"].(map[string]any)["ok"] != true {
		t.Fatalf("call_tool = %#v, %v", out, err)
	}
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "bt_mcp.call_tool", Credentials: btMCPCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "bt_mcp.call_tool", Credentials: btMCPCredentials, Input: map[string]any{"toolName": "status", "arguments": "bad"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "bt_mcp.list_tools"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "bt_mcp.unknown", Credentials: btMCPCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}

func TestBtMCPUpstreamError(t *testing.T) {
	t.Parallel()
	executor := newBtMCPTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "bt-secret-token failed", http.StatusBadGateway)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bt_mcp.list_tools", Credentials: btMCPCredentials})
	if err == nil || strings.Contains(err.Error(), "bt-secret-token") {
		t.Fatalf("error = %v", err)
	}
}
