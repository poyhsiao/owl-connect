package marketing

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newSorftimeMCPTestServer(t *testing.T, toolName string, result *mcp.CallToolResult) (*sorftimeMCPExecutor, *string) {
	t.Helper()
	var gotAuthorization string
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-sorftime-mcp", Version: "1.0"}, nil)
	server.AddTool(&mcp.Tool{Name: toolName, InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return result, nil
		})
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuthorization = r.Header.Get("authorization")
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(httpServer.Close)
	executor := NewSorftimeMCPExecutor()
	executor.client, executor.endpoint = httpServer.Client(), httpServer.URL
	return executor, &gotAuthorization
}

func TestSorftimeMCPActions(t *testing.T) {
	t.Parallel()

	result := &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: `{"data":{"asin":"B0ABC"},"doc":{"asin":"ASIN"},"extra":1}`}}}
	executor, gotAuthorization := newSorftimeMCPTestServer(t, "product_detail", result)

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "sorftime_mcp.amazon_get_product",
		Credentials: `{"apiKey":"sorftime-mcp-secret"}`,
		Input:       map[string]any{"productId": "B0ABC", "site": "US"},
	})
	if err != nil {
		t.Fatalf("amazon_get_product: %v", err)
	}
	if *gotAuthorization != "Bearer sorftime-mcp-secret" {
		t.Fatalf("authorization = %q", *gotAuthorization)
	}
	payload, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("output = %T", out)
	}
	data, ok := payload["data"].(map[string]any)
	if !ok || data["asin"] != "B0ABC" {
		t.Fatalf("data = %#v", payload)
	}
	if payload["fieldDescriptions"] == nil {
		t.Fatalf("missing fieldDescriptions in %#v", payload)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sorftime_mcp.list_tools", Credentials: `{"apiKey":"sorftime-mcp-secret"}`,
	})
	if err != nil {
		t.Fatalf("list_tools: %v", err)
	}
	tools, ok := out.(map[string]any)["tools"].([]any)
	if !ok || len(tools) != 1 {
		t.Fatalf("tools = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sorftime_mcp.call_tool", Credentials: `{"apiKey":"sorftime-mcp-secret"}`,
		Input: map[string]any{"toolName": "product_detail", "arguments": map[string]any{"asin": "B0ABC"}},
	})
	if err != nil {
		t.Fatalf("call_tool: %v", err)
	}
	if _, ok := out.(map[string]any)["result"]; !ok {
		t.Fatalf("call_tool result = %#v", out)
	}
}

func TestSorftimeMCPValidationAndErrors(t *testing.T) {
	t.Parallel()

	result := &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: `{"data":{}}`}}}
	executor, _ := newSorftimeMCPTestServer(t, "product_detail", result)

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sorftime_mcp.list_tools", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sorftime_mcp.call_tool", Credentials: `{"apiKey":"k"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sorftime_mcp.amazon_get_product_trend", Credentials: `{"apiKey":"k"}`,
		Input: map[string]any{"metric": "bogus"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sorftime_mcp.unknown", Credentials: `{"apiKey":"k"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sorftime_mcp.list_tools", Credentials: `{"apiKey":"sorftime-mcp-secret"}`})
	if err != nil {
		t.Fatalf("list_tools: %v", err)
	}
}
