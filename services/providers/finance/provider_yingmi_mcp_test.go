package finance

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

func TestYingmiMCPExecutor(t *testing.T) {
	t.Parallel()

	var gotAPIKey string
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-yingmi", Version: "1.0"}, nil)
	server.AddTool(&mcp.Tool{Name: "lookup", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{StructuredContent: map[string]any{"ok": true}}, nil
		})
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAPIKey = r.Header.Get("x-api-key")
		handler.ServeHTTP(w, r)
	}))
	defer httpServer.Close()

	executor := NewYingmiMCPExecutor()
	executor.client, executor.baseURL = httpServer.Client(), httpServer.URL

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "yingmi_mcp.list_tools", Credentials: `{"apiKey":"test-secret"}`,
	})
	if err != nil {
		t.Fatalf("list_tools: %v", err)
	}
	if gotAPIKey != "test-secret" {
		t.Fatalf("x-api-key = %q", gotAPIKey)
	}
	tools, ok := out.(map[string]any)["tools"].([]any)
	if !ok || len(tools) != 1 {
		t.Fatalf("tools = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "yingmi_mcp.call_tool", Credentials: `{"apiKey":"test-secret"}`,
		Input: map[string]any{"toolName": "lookup", "arguments": map[string]any{"q": "x"}},
	})
	if err != nil {
		t.Fatalf("call_tool: %v", err)
	}
	result, ok := out.(map[string]any)["result"].(map[string]any)
	if !ok || result["ok"] != true {
		t.Fatalf("result = %#v", out)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "yingmi_mcp.list_tools"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "yingmi_mcp.call_tool", Credentials: `{"apiKey":"test-secret"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "yingmi_mcp.call_tool", Credentials: `{"apiKey":"test-secret"}`, Input: map[string]any{"toolName": "lookup", "arguments": "bad"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "yingmi_mcp.unknown", Credentials: `{"apiKey":"test-secret"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}

func TestYingmiMCPUpstreamError(t *testing.T) {
	t.Parallel()
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"test-secret upstream"}`))
	}))
	defer httpServer.Close()
	executor := NewYingmiMCPExecutor()
	executor.client, executor.baseURL = httpServer.Client(), httpServer.URL

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "yingmi_mcp.list_tools", Credentials: `{"apiKey":"test-secret"}`,
	})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
