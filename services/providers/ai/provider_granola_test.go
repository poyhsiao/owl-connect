package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers/providertest"
)

const granolaTestCredentials = `{"accessToken":"test-secret"}`

func newGranolaTestExecutor(t *testing.T, handler http.HandlerFunc) *GranolaExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGranolaExecutor()
	executor.client, executor.endpoint = server.Client(), server.URL
	return executor
}

func granolaTestMCPServer(t *testing.T, fail bool) http.HandlerFunc {
	t.Helper()
	mcpServer := mcp.NewServer(&mcp.Implementation{Name: "fake-granola", Version: "1.0"}, nil)
	mcpServer.AddTool(
		&mcp.Tool{Name: "list_meetings", Description: "Sample tool.", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if fail {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "tool exploded test-secret"}}}, nil
			}
			var arguments map[string]any
			_ = json.Unmarshal(request.Params.Arguments, &arguments)
			return &mcp.CallToolResult{StructuredContent: map[string]any{"ok": true, "arguments": arguments}}, nil
		},
	)
	mcpServer.AddTool(
		&mcp.Tool{Name: "get_meetings", Description: "Sample tool.", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if fail {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "tool exploded test-secret"}}}, nil
			}
			var arguments map[string]any
			_ = json.Unmarshal(request.Params.Arguments, &arguments)
			return &mcp.CallToolResult{StructuredContent: map[string]any{"ok": true, "arguments": arguments}}, nil
		},
	)
	mcpServer.AddTool(
		&mcp.Tool{Name: "get_meeting_transcript", Description: "Sample tool.", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if fail {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "tool exploded test-secret"}}}, nil
			}
			var arguments map[string]any
			_ = json.Unmarshal(request.Params.Arguments, &arguments)
			return &mcp.CallToolResult{StructuredContent: map[string]any{"ok": true, "arguments": arguments}}, nil
		},
	)
	mcpServer.AddTool(
		&mcp.Tool{Name: "list_meeting_folders", Description: "Sample tool.", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if fail {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "tool exploded test-secret"}}}, nil
			}
			var arguments map[string]any
			_ = json.Unmarshal(request.Params.Arguments, &arguments)
			return &mcp.CallToolResult{StructuredContent: map[string]any{"ok": true, "arguments": arguments}}, nil
		},
	)
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return mcpServer }, nil)
	return func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("authorization"); got != "Bearer test-secret" && got != "Bearer minted-secret" {
			t.Errorf("unexpected bearer auth: %q", got)
		}
		handler.ServeHTTP(w, r)
	}
}

func TestGranolaActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "granola.list_meetings", input: map[string]any{}},
		{action: "granola.list_folders", input: map[string]any{}},
		{action: "granola.get_note", input: map[string]any{"note_id": "n1"}},
		{action: "granola.get_meetings", input: map[string]any{"meeting_ids": []any{"m1"}}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newGranolaTestExecutor(t, granolaTestMCPServer(t, false))
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: granolaTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) failed: %v", tc.action, err)
			}
			record, ok := result.(map[string]any)
			if !ok {
				t.Fatalf("Execute(%s) = %#v", tc.action, result)
			}
			if strings.HasSuffix(tc.action, ".list_tools") {
				if _, ok := record["tools"]; !ok {
					t.Fatalf("list_tools result = %#v", result)
				}
			}
		})
	}
}

func TestGranolaTokenExchange(t *testing.T) {
	t.Parallel()
	mcpHandler := granolaTestMCPServer(t, false)
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/token" {
			if err := r.ParseForm(); err != nil || r.Form.Get("grant_type") != "client_credentials" {
				t.Errorf("unexpected token exchange form: %v", r.Form)
			}
			w.Header().Set("content-type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"minted-secret"}`))
			return
		}
		mcpHandler(w, r)
	})
	executor := NewGranolaExecutor()
	executor.client, executor.endpoint = server.Client(), server.URL
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "granola.list_meetings",
		Credentials: `{"clientId":"client-id","clientSecret":"client-secret","tokenUrl":"` + server.URL + `/oauth/token"}`,
	})
	if err != nil {
		t.Fatalf("token exchange Execute failed: %v", err)
	}
}

func TestGranolaValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newGranolaTestExecutor(t, granolaTestMCPServer(t, false))

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "granola.list_meetings", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "granola.list_meetings", Credentials: `{"clientId":"cid"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "granola" + ".unknown", Credentials: granolaTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	failed := newGranolaTestExecutor(t, granolaTestMCPServer(t, true))
	_, err = failed.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "granola.get_meetings", Credentials: granolaTestCredentials, Input: map[string]any{"meeting_ids": []any{"m1"}},
	})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("tool error = %v", err)
	}
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
}
