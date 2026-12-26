package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers/providertest"
)

func kolspriteMcpTestExecutor(t *testing.T, server *mcp.Server) *kolspriteMcpExecutor {
	t.Helper()
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	httpServer := providertest.NewProviderTestServer(t, handler.ServeHTTP)
	executor := NewKolspriteMcpExecutor()
	executor.client, executor.endpoint = httpServer.Client(), httpServer.URL

	return executor
}

func kolspriteMcpTestServer() *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-kolsprite", Version: "1.0"}, nil)
	server.AddTool(
		&mcp.Tool{Name: "creator_category_list", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{
				Text: `{"success":true,"code":"OK","data":{"categories":["Beauty"]}}`,
			}}}, nil
		},
	)
	server.AddTool(
		&mcp.Tool{Name: "product_search", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var arguments map[string]any
			_ = json.Unmarshal(request.Params.Arguments, &arguments)
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{
				Text: `{"success":true,"code":"OK","data":{"keyword":"` + providersString(arguments["keyword"]) + `"}}`,
			}}}, nil
		},
	)
	server.AddTool(
		&mcp.Tool{Name: "fail_tool", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "KOLSprite E401: bad secret-key"}}}, nil
		},
	)

	return server
}

func providersString(value any) string {
	text, _ := value.(string)
	return text
}

func TestKolspriteMcpExecutorTools(t *testing.T) {
	t.Parallel()
	executor := kolspriteMcpTestExecutor(t, kolspriteMcpTestServer())
	ctx := context.Background()
	credentials := `{"apiKey":"kolsprite-secret"}`

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "kolsprite_mcp.creator_category_list", Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("creator_category_list: %v", err)
	}
	if record := out.(map[string]any); record["data"].(map[string]any)["categories"].([]any)[0] != "Beauty" {
		t.Fatalf("out = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "kolsprite_mcp.product_search", Credentials: credentials,
		Input: map[string]any{"keyword": "shoes", "page_num": float64(1), "page_size": float64(20)},
	})
	if err != nil {
		t.Fatalf("product_search: %v", err)
	}
	if record := out.(map[string]any); record["data"].(map[string]any)["keyword"] != "shoes" {
		t.Fatalf("out = %#v", out)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "kolsprite_mcp.product_search", Credentials: credentials,
		Input: map[string]any{"page_num": float64(20), "page_size": float64(100)},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kolsprite_mcp.creator_category_list", Credentials: "{}"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kolsprite_mcp.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
