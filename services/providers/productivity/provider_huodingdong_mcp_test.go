package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers/providertest"
)

const huodingdongMcpCredentials = `{"apiKey":"hdd-secret-key"}`

func newHuodingdongMcpTestExecutor(t *testing.T, server *mcp.Server) *huodingdongMcpExecutor {
	t.Helper()

	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	httpServer := providertest.NewProviderTestServer(t, handler.ServeHTTP)
	executor := NewHuodingdongMcpExecutor()
	executor.client, executor.endpoint = httpServer.Client(), httpServer.URL

	return executor
}

func huodingdongMcpTestServer() *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-huodingdong", Version: "1.0"}, nil)
	server.AddTool(
		&mcp.Tool{Name: "hdd_product_pricing_simulation", Description: "Simulate pricing.", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var arguments map[string]any
			_ = json.Unmarshal(request.Params.Arguments, &arguments)
			return &mcp.CallToolResult{StructuredContent: map[string]any{"region": arguments["region"], "profit": 42}}, nil
		},
	)
	server.AddTool(
		&mcp.Tool{Name: "fail", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "tool exploded"}}}, nil
		},
	)

	return server
}

func TestHuodingdongMcpListAndCallTool(t *testing.T) {
	t.Parallel()

	executor := newHuodingdongMcpTestExecutor(t, huodingdongMcpTestServer())
	tools, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "huodingdong_mcp.list_tools", Input: map[string]any{}, Credentials: huodingdongMcpCredentials,
	})
	if err != nil {
		t.Fatalf("list_tools: %v", err)
	}
	toolList := tools.(map[string]any)["tools"].([]any)
	if len(toolList) != 2 {
		t.Fatalf("tools = %#v", toolList)
	}

	result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "huodingdong_mcp.call_tool",
		Input: map[string]any{
			"toolName":  "hdd_product_pricing_simulation",
			"arguments": map[string]any{"region": "SG", "sku": "A1"},
		},
		Credentials: huodingdongMcpCredentials,
	})
	if err != nil {
		t.Fatalf("call_tool: %v", err)
	}
	if result.(map[string]any)["result"].(map[string]any)["profit"] != float64(42) {
		t.Fatalf("result = %#v", result)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "huodingdong_mcp.call_tool",
		Input:       map[string]any{"toolName": "fail"},
		Credentials: huodingdongMcpCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestHuodingdongMcpInputValidation(t *testing.T) {
	t.Parallel()

	executor := newHuodingdongMcpTestExecutor(t, huodingdongMcpTestServer())
	for _, test := range []struct {
		name  string
		input map[string]any
	}{
		{"missing toolName", map[string]any{}},
		{"arguments not object", map[string]any{"toolName": "x", "arguments": "bad"}},
		{"pricing simulation without region", map[string]any{"toolName": "hdd_product_pricing_simulation", "arguments": map[string]any{}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "huodingdong_mcp.call_tool", Input: test.input, Credentials: huodingdongMcpCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestHuodingdongMcpCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newHuodingdongMcpTestExecutor(t, huodingdongMcpTestServer())
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "huodingdong_mcp.list_tools", Input: map[string]any{}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	httpServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"invalid hdd-secret-key"}`)
	})
	failing := NewHuodingdongMcpExecutor()
	failing.client, failing.endpoint = httpServer.Client(), httpServer.URL
	_, err := failing.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "huodingdong_mcp.list_tools", Input: map[string]any{}, Credentials: huodingdongMcpCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "hdd-secret-key") {
		t.Fatalf("error leaked key: %v", err)
	}
}

func TestHuodingdongMcpUnknownAction(t *testing.T) {
	t.Parallel()

	_, err := NewHuodingdongMcpExecutor().Execute(context.Background(), contract.ExecuteRequest{ActionID: "huodingdong_mcp.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
