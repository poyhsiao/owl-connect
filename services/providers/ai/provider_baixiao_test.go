package ai

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers/providertest"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
)

func baixiaoTestExecutor(t *testing.T, server *mcp.Server) *baixiaoExecutor {
	t.Helper()

	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	httpServer := providertest.NewProviderTestServer(t, handler.ServeHTTP)
	executor := NewBaixiaoExecutor()
	executor.client = httpServer.Client()
	executor.endpoint = httpServer.URL

	return executor
}

func baixiaoTestServer() *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-baixiao", Version: "1.0"}, nil)
	server.AddTool(
		&mcp.Tool{Name: "echo", Description: "Echo a value.", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var arguments map[string]any
			_ = json.Unmarshal(request.Params.Arguments, &arguments)

			return &mcp.CallToolResult{StructuredContent: map[string]any{"echo": arguments["value"]}}, nil
		},
	)
	server.AddTool(
		&mcp.Tool{Name: "baixiao_list_my_kbs", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{StructuredContent: map[string]any{"collections": []any{"kb-1"}}}, nil
		},
	)
	server.AddTool(
		&mcp.Tool{Name: "fail", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "tool exploded"}}}, nil
		},
	)
	server.AddTool(
		&mcp.Tool{Name: "unauthorized", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{StructuredContent: map[string]any{"error": "unauthorized", "message": "bad key"}}, nil
		},
	)

	return server
}

func TestBaixiaoToolsAndCalls(t *testing.T) {
	t.Parallel()
	executor := baixiaoTestExecutor(t, baixiaoTestServer())

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "baixiao.list_tools",
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("list_tools: %v", err)
	}
	tools := out.(map[string]any)["tools"].([]any)
	names := make(map[string]bool, len(tools))
	for _, tool := range tools {
		names[tool.(map[string]any)["name"].(string)] = true
	}
	if len(tools) != 4 || !names["echo"] || !names["baixiao_list_my_kbs"] {
		t.Fatalf("tools = %#v", tools)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "baixiao.call_tool",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"toolName": "echo", "arguments": map[string]any{"value": "hello"}},
	})
	if err != nil {
		t.Fatalf("call_tool: %v", err)
	}
	if result := out.(map[string]any)["result"].(map[string]any); result["echo"] != "hello" {
		t.Fatalf("result = %#v", result)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "baixiao.list_my_kbs",
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("list_my_kbs: %v", err)
	}
	if result := out.(map[string]any)["result"].(map[string]any); result["collections"].([]any)[0] != "kb-1" {
		t.Fatalf("result = %#v", result)
	}
}

func TestBaixiaoInputAndUpstreamErrors(t *testing.T) {
	t.Parallel()
	executor := baixiaoTestExecutor(t, baixiaoTestServer())

	for _, test := range []struct {
		name  string
		input map[string]any
		code  string
	}{
		{"tool error", map[string]any{"toolName": "fail"}, "provider_error"},
		{"tool reported error", map[string]any{"toolName": "unauthorized"}, "provider_error"},
		{"missing tool name", map[string]any{}, "invalid_input"},
		{"non-object arguments", map[string]any{"toolName": "echo", "arguments": "nope"}, "invalid_input"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "baixiao.call_tool",
				Input:       test.input,
				Credentials: `{"apiKey":"secret"}`,
			})
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "baixiao.unknown",
		Credentials: `{"apiKey":"secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestBaixiaoCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := baixiaoTestExecutor(t, baixiaoTestServer())

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "baixiao.list_tools",
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestBaixiaoProxySendsSingleBearerPrefix(t *testing.T) {
	t.Parallel()

	var authorization string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	proxy := NewBaixiaoProxy()
	proxy.origin = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = func(string) ([]net.IP, error) { return []net.IP{net.ParseIP("93.184.216.34")}, nil }
	cfg := config.FromEnv(config.NewEnv(map[string]string{"APP_KEY": "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="}))
	ctx := laraveltest.New(t, laravel.Options{Config: cfg}).Context()

	if _, err := proxy.Proxy(ctx, contract.ProxyRequest{Path: "/mcp", Credentials: `{"apiKey":"secret"}`}); err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if authorization != "Bearer secret" {
		t.Fatalf("authorization = %q", authorization)
	}
}
