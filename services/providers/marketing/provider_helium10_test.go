package marketing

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

const helium10TestCredentials = `{"accessToken":"test-secret"}`

func newHelium10TestExecutor(t *testing.T, handler http.HandlerFunc) *Helium10Executor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewHelium10Executor()
	executor.client, executor.endpoint = server.Client(), server.URL
	return executor
}

func helium10TestMCPServer(t *testing.T, fail bool) http.HandlerFunc {
	t.Helper()
	mcpServer := mcp.NewServer(&mcp.Implementation{Name: "fake-helium10", Version: "1.0"}, nil)
	mcpServer.AddTool(
		&mcp.Tool{Name: "sample_tool", Description: "Sample tool.", InputSchema: map[string]any{"type": "object"}},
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

func TestHelium10Actions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "helium10.list_tools", input: map[string]any{}},
		{action: "helium10.call_tool", input: map[string]any{"arguments": map[string]any{"x": "y"}, "toolName": "sample_tool"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newHelium10TestExecutor(t, helium10TestMCPServer(t, false))
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: helium10TestCredentials, Input: tc.input,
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

func TestHelium10TokenExchange(t *testing.T) {
	t.Parallel()
	mcpHandler := helium10TestMCPServer(t, false)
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
	executor := NewHelium10Executor()
	executor.client, executor.endpoint = server.Client(), server.URL
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "helium10.list_tools",
		Credentials: `{"clientId":"client-id","clientSecret":"client-secret","tokenUrl":"` + server.URL + `/oauth/token"}`,
	})
	if err != nil {
		t.Fatalf("token exchange Execute failed: %v", err)
	}
}

func TestHelium10ValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newHelium10TestExecutor(t, helium10TestMCPServer(t, false))

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "helium10.list_tools", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "helium10.list_tools", Credentials: `{"clientId":"cid"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "helium10" + ".unknown", Credentials: helium10TestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	failed := newHelium10TestExecutor(t, helium10TestMCPServer(t, true))
	_, err = failed.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "helium10.call_tool", Credentials: helium10TestCredentials, Input: map[string]any{"arguments": map[string]any{"x": "y"}, "toolName": "sample_tool"},
	})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("tool error = %v", err)
	}
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
}
