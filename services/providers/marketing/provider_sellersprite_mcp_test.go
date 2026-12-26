package marketing

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers/providertest"
)

const sellerspriteMCPTestCredentials = `{"apiKey":"sellersprite-secret"}`

func newSellerspriteMCPTestExecutor(t *testing.T, server *mcp.Server) *sellerspriteMCPExecutor {
	t.Helper()
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	httpServer := providertest.NewProviderTestServer(t, handler.ServeHTTP)
	executor := NewSellerspriteMcpExecutor()
	executor.client, executor.endpoint = httpServer.Client(), httpServer.URL
	return executor
}

func sellerspriteMCPTestServer() *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-sellersprite-mcp", Version: "1.0"}, nil)
	server.AddTool(
		&mcp.Tool{Name: "asin_detail", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var args map[string]any
			_ = json.Unmarshal(req.Params.Arguments, &args)
			return &mcp.CallToolResult{StructuredContent: map[string]any{"asin": args["asin"]}}, nil
		},
	)
	server.AddTool(
		&mcp.Tool{Name: "traffic_extend", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var args map[string]any
			_ = json.Unmarshal(req.Params.Arguments, &args)
			return &mcp.CallToolResult{StructuredContent: map[string]any{"queryType": args["queryType"]}}, nil
		},
	)
	server.AddTool(
		&mcp.Tool{Name: "bad_param", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: `{"code":"ERROR_PARAM","message":"bad param"}`}}}, nil
		},
	)
	return server
}

func TestSellerspriteMCPActions(t *testing.T) {
	t.Parallel()
	executor := newSellerspriteMCPTestExecutor(t, sellerspriteMCPTestServer())

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sellersprite_mcp.list_tools", Credentials: sellerspriteMCPTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_tools: %v", err)
	}
	if tools := out.(map[string]any)["tools"].([]any); len(tools) != 3 {
		t.Fatalf("tools = %#v", tools)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sellersprite_mcp.asin_detail", Credentials: sellerspriteMCPTestCredentials,
		Input: map[string]any{"asin": "B000000001"},
	})
	if err != nil {
		t.Fatalf("asin_detail: %v", err)
	}
	if result := out.(map[string]any)["result"].(map[string]any); result["asin"] != "B000000001" {
		t.Fatalf("result = %#v", result)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sellersprite_mcp.traffic_extend", Credentials: sellerspriteMCPTestCredentials,
	})
	if err != nil {
		t.Fatalf("traffic_extend: %v", err)
	}
	if result := out.(map[string]any)["result"].(map[string]any); fmt.Sprint(result["queryType"]) != "2" {
		t.Fatalf("result = %#v", result)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sellersprite_mcp.call_tool", Credentials: sellerspriteMCPTestCredentials,
		Input: map[string]any{"toolName": "asin_detail", "arguments": map[string]any{"asin": "B000000002"}},
	})
	if err != nil {
		t.Fatalf("call_tool: %v", err)
	}
	if result := out.(map[string]any)["result"].(map[string]any); result["asin"] != "B000000002" {
		t.Fatalf("result = %#v", result)
	}
}

func TestSellerspriteMCPValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSellerspriteMCPTestExecutor(t, sellerspriteMCPTestServer())

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sellersprite_mcp.asin_detail", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sellersprite_mcp.unknown", Credentials: sellerspriteMCPTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sellersprite_mcp.call_tool", Credentials: sellerspriteMCPTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sellersprite_mcp.call_tool", Credentials: sellerspriteMCPTestCredentials,
		Input: map[string]any{"toolName": "bad_param"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if strings.Contains(err.Error(), "sellersprite-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
