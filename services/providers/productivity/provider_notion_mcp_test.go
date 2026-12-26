package productivity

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

const notionMCPTestCredentials = `{"accessToken":"test-secret","tokenType":"Bearer"}`

func newNotionMCPTestExecutor(t *testing.T, handler http.Handler) *NotionMCPExecutor {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	executor := NewNotionMCPExecutor()
	executor.client, executor.endpoint = server.Client(), server.URL
	return executor
}

func TestNotionMCPActions(t *testing.T) {
	t.Parallel()
	var gotAuthorization string
	mcpServer := mcp.NewServer(&mcp.Implementation{Name: "fake-notion-mcp", Version: "1.0"}, nil)
	for _, name := range notionMCPSpec.Tools {
		mcpServer.AddTool(&mcp.Tool{Name: name, InputSchema: map[string]any{"type": "object"}},
			func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return &mcp.CallToolResult{StructuredContent: map[string]any{"ok": true}}, nil
			})
	}
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return mcpServer }, nil)
	executor := newNotionMCPTestExecutor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuthorization = r.Header.Get("authorization")
		handler.ServeHTTP(w, r)
	}))

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{action: "notion_mcp.get_self"},
		{action: "notion_mcp.fetch_page", input: map[string]any{"id": "page-1"}},
		{action: "notion_mcp.create_comment", input: map[string]any{"page_id": "page-1", "markdown": "hello"}},
	} {
		t.Run(tc.action, func(t *testing.T) {
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: notionMCPTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) failed: %v", tc.action, err)
			}
			if gotAuthorization != "Bearer test-secret" {
				t.Fatalf("authorization = %q", gotAuthorization)
			}
			record, ok := result.(map[string]any)["result"].(map[string]any)
			if !ok || record["ok"] != true {
				t.Fatalf("Execute(%s) = %#v", tc.action, result)
			}
		})
	}
}

func TestNotionMCPValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newNotionMCPTestExecutor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	}))

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "notion_mcp.get_self", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "notion_mcp.fetch_page", Credentials: notionMCPTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "notion_mcp.unknown", Credentials: notionMCPTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "notion_mcp.get_self", Credentials: notionMCPTestCredentials})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
