package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestBaizhiMCPExecutor(t *testing.T) {
	t.Parallel()

	var gotAuthorization string
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-baizhi", Version: "1.0"}, nil)
	add := func(tool *mcp.Tool, result *mcp.CallToolResult) {
		server.AddTool(tool, func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var arguments map[string]any
			_ = json.Unmarshal(request.Params.Arguments, &arguments)
			_ = arguments

			return result, nil
		})
	}
	destructive := true
	add(&mcp.Tool{Name: "websearch_search", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}, InputSchema: map[string]any{"type": "object"}},
		&mcp.CallToolResult{StructuredContent: map[string]any{"source": "search"}})
	add(&mcp.Tool{Name: "web_scrape", InputSchema: map[string]any{"type": "object"}},
		&mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "page"}}})
	add(&mcp.Tool{Name: "delete_all", Annotations: &mcp.ToolAnnotations{DestructiveHint: &destructive}, InputSchema: map[string]any{"type": "object"}},
		&mcp.CallToolResult{StructuredContent: map[string]any{"deleted": true}})
	add(&mcp.Tool{Name: "other", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}, InputSchema: map[string]any{"type": "object"}},
		&mcp.CallToolResult{StructuredContent: map[string]any{"other": true}})

	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuthorization = r.Header.Get("Authorization")
		handler.ServeHTTP(w, r)
	}))

	executor := NewBaizhiMCPExecutor()
	executor.client, executor.baseURL = httpServer.Client(), httpServer.URL

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "baizhi_mcp.list_tools",
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("list_tools: %v", err)
	}
	if gotAuthorization != "Bearer secret" {
		t.Fatalf("authorization = %q", gotAuthorization)
	}
	tools := out.(map[string]any)["tools"].([]any)
	names := map[string]bool{}
	for _, tool := range tools {
		names[tool.(map[string]any)["name"].(string)] = true
	}
	if len(tools) != 2 || !names["websearch_search"] || !names["web_scrape"] {
		t.Fatalf("tools = %#v", tools)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "baizhi_mcp.call_tool",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"toolName": "websearch_search", "arguments": map[string]any{"query": "x"}},
	})
	if err != nil {
		t.Fatalf("call_tool: %v", err)
	}
	if result := out.(map[string]any)["result"].(map[string]any); result["source"] != "search" {
		t.Fatalf("result = %#v", result)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "baizhi_mcp.call_tool",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"toolName": "delete_all"},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "baizhi_mcp.call_tool",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"toolName": "web_scrape", "arguments": "nope"},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "baizhi_mcp.call_tool",
		Credentials: `{"apiKey":"Bearer secret"}`,
		Input:       map[string]any{"toolName": "websearch_search"},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "baizhi_mcp.list_tools"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "baizhi_mcp.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestBaizhiMCPUpstreamError(t *testing.T) {
	t.Parallel()

	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	executor := NewBaizhiMCPExecutor()
	executor.client, executor.baseURL = httpServer.Client(), httpServer.URL

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "baizhi_mcp.list_tools",
		Credentials: `{"apiKey":"secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
