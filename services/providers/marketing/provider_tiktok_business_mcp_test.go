package marketing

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

func TestTikTokBusinessMCPExecutor(t *testing.T) {
	t.Parallel()

	var gotAuth string
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-tiktok-mcp", Version: "1.0"}, nil)
	server.AddTool(&mcp.Tool{Name: "lookup", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{StructuredContent: map[string]any{"ok": true}}, nil
		})
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("authorization")
		handler.ServeHTTP(w, r)
	}))
	defer httpServer.Close()

	executor := NewTikTokBusinessMCPExecutor()
	executor.client, executor.baseURL = httpServer.Client(), httpServer.URL

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "tiktok_business_mcp.list_tools", Credentials: `{"accessToken":"test-secret"}`,
	})
	if err != nil {
		t.Fatalf("list_tools: %v", err)
	}
	if gotAuth != "Bearer test-secret" {
		t.Fatalf("authorization = %q", gotAuth)
	}
	tools, ok := out.(map[string]any)["tools"].([]any)
	if !ok || len(tools) != 1 {
		t.Fatalf("tools = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "tiktok_business_mcp.call_tool", Credentials: `{"accessToken":"test-secret"}`,
		Input: map[string]any{"toolName": "lookup", "arguments": map[string]any{"q": "x"}},
	})
	if err != nil {
		t.Fatalf("call_tool: %v", err)
	}
	result, ok := out.(map[string]any)["result"].(map[string]any)
	if !ok || result["ok"] != true {
		t.Fatalf("result = %#v", out)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tiktok_business_mcp.list_tools"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tiktok_business_mcp.call_tool", Credentials: `{"accessToken":"test-secret"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tiktok_business_mcp.call_tool", Credentials: `{"accessToken":"test-secret"}`, Input: map[string]any{"toolName": "lookup", "arguments": "bad"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tiktok_business_mcp.unknown", Credentials: `{"accessToken":"test-secret"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}

func TestTikTokBusinessMCPTokenExchangeAndUpstreamError(t *testing.T) {
	t.Parallel()

	var gotAuth string
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-tiktok-mcp", Version: "1.0"}, nil)
	server.AddTool(&mcp.Tool{Name: "lookup", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{StructuredContent: map[string]any{"ok": true}}, nil
		})
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/token" {
			w.Header().Set("content-type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"minted-secret"}`))
			return
		}
		gotAuth = r.Header.Get("authorization")
		handler.ServeHTTP(w, r)
	}))
	defer httpServer.Close()

	executor := NewTikTokBusinessMCPExecutor()
	executor.client, executor.baseURL = httpServer.Client(), httpServer.URL
	executor.tokenURL = httpServer.URL + "/oauth/token"

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "tiktok_business_mcp.list_tools",
		Credentials: `{"clientId":"client-id","clientSecret":"client-secret"}`,
	})
	if err != nil {
		t.Fatalf("token exchange list_tools: %v", err)
	}
	if gotAuth != "Bearer minted-secret" {
		t.Fatalf("authorization = %q", gotAuth)
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"test-secret upstream"}`))
	}))
	defer bad.Close()
	executor.client, executor.baseURL = bad.Client(), bad.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "tiktok_business_mcp.list_tools", Credentials: `{"accessToken":"test-secret"}`,
	})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
