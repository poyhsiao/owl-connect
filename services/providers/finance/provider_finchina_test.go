package finance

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

const finchinaTestCredentials = `{"apiKey":"secret"}`

func finchinaTestExecutor(t *testing.T, toolHandler func(name string, args map[string]any) (*mcp.CallToolResult, error)) *finchinaExecutor {
	t.Helper()

	server := mcp.NewServer(&mcp.Implementation{Name: "fake-finchina", Version: "1.0"}, nil)
	for _, name := range []string{"execute_tool", "caihui_mcp_metadata", "query_enterprise_profile"} {
		name := name
		server.AddTool(
			&mcp.Tool{Name: name, Description: name + " tool", InputSchema: map[string]any{"type": "object"}},
			func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				args := map[string]any{}
				_ = json.Unmarshal(request.Params.Arguments, &args)
				return toolHandler(name, args)
			},
		)
	}
	httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil))
	t.Cleanup(httpServer.Close)

	executor := NewFinchinaExecutor()
	executor.client, executor.endpoint = httpServer.Client(), httpServer.URL

	return executor
}

func finchinaSuccess(_ string, args map[string]any) (*mcp.CallToolResult, error) {
	return &mcp.CallToolResult{
		StructuredContent: map[string]any{
			"status": map[string]any{"code": 0},
			"data":   map[string]any{"arguments": args},
		},
	}, nil
}

func finchinaExecute(executor *finchinaExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFinchinaExecutorActions(t *testing.T) {
	t.Parallel()

	var lastTool string
	var lastArgs map[string]any
	executor := finchinaTestExecutor(t, func(name string, args map[string]any) (*mcp.CallToolResult, error) {
		lastTool, lastArgs = name, args
		return finchinaSuccess(name, args)
	})

	out, err := finchinaExecute(executor, "finchina.list_tools", nil, finchinaTestCredentials)
	if err != nil {
		t.Fatalf("list_tools: %v", err)
	}
	tools, ok := out.(map[string]any)["tools"].([]any)
	if !ok || len(tools) != 3 {
		t.Fatalf("tools = %#v", out)
	}

	out, err = finchinaExecute(executor, "finchina.discover_tools", map[string]any{"toolName": "query_enterprise_profile"}, finchinaTestCredentials)
	if err != nil {
		t.Fatalf("discover_tools: %v", err)
	}
	if lastTool != "query_enterprise_profile" || len(lastArgs) != 0 {
		t.Fatalf("discover_tools called %s with %#v", lastTool, lastArgs)
	}
	if out.(map[string]any)["result"] == nil {
		t.Fatalf("discover_tools output = %#v", out)
	}

	out, err = finchinaExecute(executor, "finchina.get_metadata", map[string]any{"arguments": map[string]any{"key": "indicator"}}, finchinaTestCredentials)
	if err != nil {
		t.Fatalf("get_metadata: %v", err)
	}
	if lastTool != "caihui_mcp_metadata" {
		t.Fatalf("get_metadata called %s", lastTool)
	}
	if out.(map[string]any)["result"] == nil {
		t.Fatalf("get_metadata output = %#v", out)
	}

	out, err = finchinaExecute(executor, "finchina.execute_tool", map[string]any{
		"toolName": "query_custom", "arguments": map[string]any{"page": 2},
	}, finchinaTestCredentials)
	if err != nil {
		t.Fatalf("execute_tool: %v", err)
	}
	if lastTool != "execute_tool" || lastArgs["tool_name"] != "query_custom" {
		t.Fatalf("execute_tool called %s with %#v", lastTool, lastArgs)
	}
	if out.(map[string]any)["data"] == nil || out.(map[string]any)["status"] == nil {
		t.Fatalf("execute_tool output = %#v", out)
	}

	out, err = finchinaExecute(executor, "finchina.get_company_financial_metrics", map[string]any{
		"companies":  []any{"示例公司"},
		"indicators": []any{"营业总收入"},
		"date":       "近三年",
		"sort":       []any{map[string]any{"field": "营业总收入", "order": "desc"}},
	}, finchinaTestCredentials)
	if err != nil {
		t.Fatalf("get_company_financial_metrics: %v", err)
	}
	query, _ := lastArgs["arguments"].(map[string]any)
	if lastTool != "execute_tool" || lastArgs["tool_name"] != "get_company_financial_metrics" ||
		query["date"] != "近三年" || query["target_company"] == nil {
		t.Fatalf("get_company_financial_metrics called %s with %#v", lastTool, lastArgs)
	}

	out, err = finchinaExecute(executor, "finchina.get_company_basic_info", map[string]any{
		"companies": []any{"示例公司"}, "indicators": []any{"注册资本"},
	}, finchinaTestCredentials)
	if err != nil {
		t.Fatalf("get_company_basic_info: %v", err)
	}
	if lastArgs["tool_name"] != "get_company_basic_info" || out.(map[string]any)["data"] == nil {
		t.Fatalf("get_company_basic_info called %s with %#v", lastTool, lastArgs)
	}
}

func TestFinchinaExecutorInputValidation(t *testing.T) {
	t.Parallel()

	executor := finchinaTestExecutor(t, finchinaSuccess)
	cases := []struct {
		action string
		input  map[string]any
		code   string
	}{
		{"finchina.unknown", nil, contract.ErrActionNotFound.Code},
		{"finchina.discover_tools", nil, contract.ErrInvalidInput.Code},
		{"finchina.discover_tools", map[string]any{"toolName": "execute_tool"}, contract.ErrInvalidInput.Code},
		{"finchina.execute_tool", nil, contract.ErrInvalidInput.Code},
		{"finchina.get_company_basic_info", map[string]any{"companies": []any{"A"}, "additionalArguments": map[string]any{"target_company": "B"}}, contract.ErrInvalidInput.Code},
		{"finchina.get_company_basic_info", map[string]any{"companies": []any{"A"}, "sort": []any{map[string]any{"field": "f", "order": "sideways"}}}, contract.ErrInvalidInput.Code},
	}
	for _, tc := range cases {
		_, err := finchinaExecute(executor, tc.action, tc.input, finchinaTestCredentials)
		providertest.AssertRuntimeCode(t, err, tc.code)
	}
}

func TestFinchinaExecutorCredentialBusinessAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := finchinaTestExecutor(t, finchinaSuccess)
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err := finchinaExecute(executor, "finchina.list_tools", nil, credentials)
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}

	businessError := finchinaTestExecutor(t, func(string, map[string]any) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{
			&mcp.TextContent{Text: `{"status":{"code":100,"error":{"message":"bad secret parameter"}},"data":{}}`},
		}}, nil
	})
	_, err := finchinaExecute(businessError, "finchina.execute_tool", map[string]any{
		"toolName": "query_test", "arguments": map[string]any{},
	}, finchinaTestCredentials)
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	upstreamError := finchinaTestExecutor(t, func(string, map[string]any) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "bad secret upstream"}}}, nil
	})
	_, err = finchinaExecute(upstreamError, "finchina.execute_tool", map[string]any{
		"toolName": "query_test", "arguments": map[string]any{},
	}, finchinaTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
