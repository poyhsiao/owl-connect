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

const linearMCPTestCredentials = `{"accessToken":"test-secret","tokenType":"Bearer"}`

func newLinearMCPTestExecutor(t *testing.T, handler http.Handler) *LinearMCPExecutor {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	executor := NewLinearMCPExecutor()
	executor.client, executor.endpoint = server.Client(), server.URL
	return executor
}

func TestLinearMCPActions(t *testing.T) {
	t.Parallel()
	var gotAuthorization string
	mcpServer := mcp.NewServer(&mcp.Implementation{Name: "fake-linear-mcp", Version: "1.0"}, nil)
	for _, name := range linearMCPSpec.Tools {
		mcpServer.AddTool(&mcp.Tool{Name: name, InputSchema: map[string]any{"type": "object"}},
			func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return &mcp.CallToolResult{StructuredContent: map[string]any{"ok": true}}, nil
			})
	}
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return mcpServer }, nil)
	executor := newLinearMCPTestExecutor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuthorization = r.Header.Get("authorization")
		handler.ServeHTTP(w, r)
	}))

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{action: "linear_mcp.get_self"},
		{action: "linear_mcp.get_issue", input: map[string]any{"id": "ENG-1"}},
		{action: "linear_mcp.create_issue", input: map[string]any{"title": "sample", "team": "ENG"}},
	} {
		t.Run(tc.action, func(t *testing.T) {
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: linearMCPTestCredentials, Input: tc.input,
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

func TestLinearMCPValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newLinearMCPTestExecutor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	}))

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "linear_mcp.get_self", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "linear_mcp.get_issue", Credentials: linearMCPTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "linear_mcp.unknown", Credentials: linearMCPTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "linear_mcp.get_self", Credentials: linearMCPTestCredentials})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
