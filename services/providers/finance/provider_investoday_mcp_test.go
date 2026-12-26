package finance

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

func investodayMCPTestExecutor(t *testing.T, server *mcp.Server) *investodayMCPExecutor {
	t.Helper()
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	httpServer := providertest.NewProviderTestServer(t, handler.ServeHTTP)
	executor := NewInvestodayMCPExecutor()
	executor.client = httpServer.Client()
	executor.endpoint = httpServer.URL + "/mcp"

	return executor
}

func investodayMCPTestServer() *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-investoday", Version: "1.0"}, nil)
	server.AddTool(
		&mcp.Tool{Name: "echo", Description: "Echo arguments.", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var arguments map[string]any
			_ = json.Unmarshal(request.Params.Arguments, &arguments)
			return &mcp.CallToolResult{StructuredContent: map[string]any{"echo": arguments["value"]}}, nil
		},
	)
	server.AddTool(
		&mcp.Tool{Name: "list_announcement_vector-search", Description: "Search announcements.", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{StructuredContent: map[string]any{"announcements": []any{}}}, nil
		},
	)
	server.AddTool(
		&mcp.Tool{Name: "entity_recognition", Description: "Recognize entities.", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{StructuredContent: map[string]any{"entities": []any{}}}, nil
		},
	)
	server.AddTool(
		&mcp.Tool{Name: "fail", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "MCP error -32602: bad input"}}}, nil
		},
	)
	return server
}

func TestInvestodayMCPExecutorActions(t *testing.T) {
	t.Parallel()
	executor := investodayMCPTestExecutor(t, investodayMCPTestServer())
	creds := `{"apiKey":"secret"}`

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "investoday_mcp.list_tools", Credentials: creds,
	})
	if err != nil {
		t.Fatalf("list_tools: %v", err)
	}
	tools := out.(map[string]any)["tools"].([]any)
	if len(tools) != 4 {
		t.Fatalf("tools = %#v", tools)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "investoday_mcp.call_tool",
		Input:       map[string]any{"toolName": "echo", "arguments": map[string]any{"value": "hello"}},
		Credentials: creds,
	})
	if err != nil {
		t.Fatalf("call_tool: %v", err)
	}
	if result := out.(map[string]any)["result"].(map[string]any); result["echo"] != "hello" {
		t.Fatalf("result = %#v", result)
	}

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "investoday_mcp.entity_recognition",
		Input:       map[string]any{"input": "some text"},
		Credentials: creds,
	}); err != nil {
		t.Fatalf("entity_recognition: %v", err)
	}
	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "investoday_mcp.search_announcements", Credentials: creds,
	}); err != nil {
		t.Fatalf("search_announcements tool mapping: %v", err)
	}
}

func TestInvestodayMCPExecutorValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := investodayMCPTestExecutor(t, investodayMCPTestServer())

	for _, credentials := range []string{"", "not-json", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "investoday_mcp.list_tools", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, test := range []struct {
		action string
		input  map[string]any
		code   string
	}{
		{"investoday_mcp.call_tool", map[string]any{}, "invalid_input"},
		{"investoday_mcp.list_stock_adjusted_quotes", map[string]any{"beginDate": "2019-01-01"}, "invalid_input"},
		{"investoday_mcp.call_tool", map[string]any{"toolName": "fail"}, "invalid_input"},
		{"investoday_mcp.unknown", map[string]any{}, "action_not_found"},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestInvestodayMCPExecutorUpstreamErrorRedactsSecret(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"invalid apiKey secret"}}`)
	})
	executor := NewInvestodayMCPExecutor()
	executor.client = server.Client()
	executor.endpoint = server.URL + "/mcp"

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "investoday_mcp.list_tools", Credentials: `{"apiKey":"secret"}`,
	})
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("error = %v, want an error with secret redacted", err)
	}
}
