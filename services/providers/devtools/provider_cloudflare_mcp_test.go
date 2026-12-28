package devtools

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

const cloudflareMcpTestCredentials = `{"accessToken":"test-secret","tokenType":"Bearer"}`

func newCloudflareMcpTestExecutor(t *testing.T, handler http.Handler) *cloudflareMcpExecutor {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	executor := NewCloudflareMcpExecutor()
	executor.client, executor.endpoint = server.Client(), server.URL
	return executor
}

func TestCloudflareMcpActions(t *testing.T) {
	t.Parallel()

	var gotAuthorization string
	fake := mcp.NewServer(&mcp.Implementation{Name: "fake-cloudflare-mcp", Version: "1.0"}, nil)
	for _, name := range []string{"docs", "search", "execute"} {
		toolName := name
		fake.AddTool(&mcp.Tool{Name: toolName, InputSchema: map[string]any{"type": "object"}},
			func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				var arguments map[string]any
				_ = json.Unmarshal(request.Params.Arguments, &arguments)
				if toolName == "docs" {
					return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: `{"doc":"r2"}`}}}, nil
				}
				return &mcp.CallToolResult{StructuredContent: map[string]any{"tool": toolName, "arguments": arguments}}, nil
			})
	}
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return fake }, nil)
	executor := newCloudflareMcpTestExecutor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuthorization = r.Header.Get("Authorization")
		handler.ServeHTTP(w, r)
	}))

	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "cloudflare_mcp.docs", input: map[string]any{"query": "r2"}},
		{action: "cloudflare_mcp.search", input: map[string]any{"code": "zone"}},
		{action: "cloudflare_mcp.execute", input: map[string]any{"code": "1+1", "account_id": "a1"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: cloudflareMcpTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) failed: %v", tc.action, err)
			}
			record, ok := result.(map[string]any)
			if !ok {
				t.Fatalf("Execute(%s) = %#v", tc.action, result)
			}
			if tc.action == "cloudflare_mcp.docs" {
				if record["doc"] != "r2" {
					t.Fatalf("Execute(%s) = %#v", tc.action, result)
				}
			} else if record["tool"] != strings.TrimPrefix(tc.action, "cloudflare_mcp.") {
				t.Fatalf("Execute(%s) = %#v", tc.action, result)
			}
			if gotAuthorization != "Bearer test-secret" {
				t.Fatalf("authorization = %q", gotAuthorization)
			}
		})
	}
}

func TestCloudflareMcpValidationAndErrors(t *testing.T) {
	t.Parallel()

	fake := mcp.NewServer(&mcp.Implementation{Name: "fake-cloudflare-mcp", Version: "1.0"}, nil)
	fake.AddTool(&mcp.Tool{Name: "search", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{StructuredContent: map[string]any{"ok": true}}, nil
		})
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return fake }, nil)
	executor := newCloudflareMcpTestExecutor(t, handler)

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "cloudflare_mcp.search", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "cloudflare_mcp.search", Credentials: cloudflareMcpTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "cloudflare_mcp.unknown", Credentials: cloudflareMcpTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	upstream := newCloudflareMcpTestExecutor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "test-secret upstream boom", http.StatusInternalServerError)
	}))
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "cloudflare_mcp.search", Credentials: cloudflareMcpTestCredentials, Input: map[string]any{"code": "x"},
	})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
