package comms

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers/providertest"
)

const tencentMeetingMCPTestCredentials = `{"apiKey":"meeting-secret"}`

func tencentMeetingMCPTestExecutor(t *testing.T, server *mcp.Server, headers map[string]string) *tencentMeetingMCPExecutor {
	t.Helper()

	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	httpServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		for key, want := range headers {
			if got := r.Header.Get(key); got != want {
				t.Errorf("header[%s] = %q, want %q", key, got, want)
			}
		}
		handler.ServeHTTP(w, r)
	})
	executor := NewTencentMeetingMCPExecutor()
	executor.client, executor.endpoint = httpServer.Client(), httpServer.URL
	return executor
}

func tencentMeetingMCPTestServer() *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-tencent-meeting", Version: "1.0"}, nil)
	server.AddTool(
		&mcp.Tool{Name: "get_user_meetings", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{StructuredContent: map[string]any{"meetings": []any{}}}, nil
		},
	)
	server.AddTool(
		&mcp.Tool{Name: "get_meeting", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{StructuredContent: map[string]any{"args": request.Params.Arguments}}, nil
		},
	)
	server.AddTool(
		&mcp.Tool{Name: "fail", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "tool failed"}}}, nil
		},
	)
	return server
}

func TestTencentMeetingMCPActions(t *testing.T) {
	t.Parallel()

	headers := map[string]string{"X-Tencent-Meeting-Token": "meeting-secret", "X-Skill-Version": "1.0.12"}
	executor := tencentMeetingMCPTestExecutor(t, tencentMeetingMCPTestServer(), headers)

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "tencent_meeting_mcp.list_tools", Credentials: tencentMeetingMCPTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_tools: %v", err)
	}
	tools := out.(map[string]any)["tools"].([]any)
	if len(tools) != 3 {
		t.Fatalf("tools = %v", tools)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "tencent_meeting_mcp.get_meeting", Credentials: tencentMeetingMCPTestCredentials,
		Input: map[string]any{"meeting_id": "m1"},
	})
	if err != nil {
		t.Fatalf("get_meeting: %v", err)
	}
	result := out.(map[string]any)["result"].(map[string]any)
	args := result["args"].(map[string]any)
	if args["meeting_id"] != "m1" {
		t.Fatalf("args = %v", args)
	}
	if _, ok := args["_client_info"]; !ok {
		t.Fatalf("missing _client_info: %v", args)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "tencent_meeting_mcp.call_tool", Credentials: tencentMeetingMCPTestCredentials,
		Input: map[string]any{"toolName": "get_user_meetings", "arguments": map[string]any{"page_size": float64(1)}},
	})
	if err != nil {
		t.Fatalf("call_tool: %v", err)
	}
	if _, ok := out.(map[string]any)["result"]; !ok {
		t.Fatalf("output = %v", out)
	}
}

func TestTencentMeetingMCPValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := tencentMeetingMCPTestExecutor(t, tencentMeetingMCPTestServer(), nil)

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tencent_meeting_mcp.get_meeting", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tencent_meeting_mcp.get_meeting", Credentials: tencentMeetingMCPTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tencent_meeting_mcp.call_tool", Credentials: tencentMeetingMCPTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tencent_meeting_mcp.call_tool", Credentials: tencentMeetingMCPTestCredentials, Input: map[string]any{"toolName": "fail"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "tool failed") {
		t.Fatalf("error = %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tencent_meeting_mcp.unknown", Credentials: tencentMeetingMCPTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
