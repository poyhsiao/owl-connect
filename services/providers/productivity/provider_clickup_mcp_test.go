package productivity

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

const clickupMcpTestCredentials = `{"accessToken":"test-secret","tokenType":"Bearer"}`

func newClickupMcpTestExecutor(t *testing.T, handler http.Handler) *clickupMcpExecutor {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	executor := NewClickupMcpExecutor()
	executor.client, executor.endpoint = server.Client(), server.URL
	return executor
}

func TestClickupMcpActions(t *testing.T) {
	t.Parallel()

	var gotAuthorization string
	fake := mcp.NewServer(&mcp.Implementation{Name: "fake-clickup-mcp", Version: "1.0"}, nil)
	calls := map[string]map[string]any{}
	for _, name := range clickupMcpTools {
		toolName := name
		fake.AddTool(&mcp.Tool{Name: toolName, InputSchema: map[string]any{"type": "object"}},
			func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				var arguments map[string]any
				_ = json.Unmarshal(request.Params.Arguments, &arguments)
				calls[toolName] = arguments
				return &mcp.CallToolResult{StructuredContent: map[string]any{"tool": toolName}}, nil
			})
	}
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return fake }, nil)
	executor := newClickupMcpTestExecutor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuthorization = r.Header.Get("Authorization")
		handler.ServeHTTP(w, r)
	}))

	cases := []struct {
		action string
		input  map[string]any
		tool   string
	}{
		{action: "clickup_mcp.search_workspace", input: map[string]any{"keywords": "x"}, tool: "clickup_search"},
		{action: "clickup_mcp.get_task", input: map[string]any{"task_id": "t1"}, tool: "clickup_get_task"},
		{action: "clickup_mcp.create_task", input: map[string]any{"name": "new", "list_id": "l1"}, tool: "clickup_create_task"},
		{action: "clickup_mcp.send_chat_message", input: map[string]any{"channel_id": "c1", "content": "hi"}, tool: "clickup_send_chat_message"},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: clickupMcpTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) failed: %v", tc.action, err)
			}
			record, ok := result.(map[string]any)
			if !ok {
				t.Fatalf("Execute(%s) = %#v", tc.action, result)
			}
			toolResult, ok := record["result"].(map[string]any)
			if !ok || toolResult["tool"] != tc.tool {
				t.Fatalf("Execute(%s) = %#v", tc.action, result)
			}
			if calls[tc.tool] == nil {
				t.Fatalf("tool %s was not called", tc.tool)
			}
			if gotAuthorization != "Bearer test-secret" {
				t.Fatalf("authorization = %q", gotAuthorization)
			}
		})
	}
}

func TestClickupMcpValidationAndErrors(t *testing.T) {
	t.Parallel()

	fake := mcp.NewServer(&mcp.Implementation{Name: "fake-clickup-mcp", Version: "1.0"}, nil)
	fake.AddTool(&mcp.Tool{Name: "clickup_get_task", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{StructuredContent: map[string]any{"ok": true}}, nil
		})
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return fake }, nil)
	executor := newClickupMcpTestExecutor(t, handler)

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "clickup_mcp.get_task", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "clickup_mcp.get_task", Credentials: clickupMcpTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "clickup_mcp.unknown", Credentials: clickupMcpTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	upstream := newClickupMcpTestExecutor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "test-secret upstream boom", http.StatusInternalServerError)
	}))
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "clickup_mcp.get_task", Credentials: clickupMcpTestCredentials, Input: map[string]any{"task_id": "t1"},
	})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
