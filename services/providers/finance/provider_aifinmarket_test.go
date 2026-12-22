package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers/providertest"
)

const aifinmarketTestCredentials = `{"apiKey":"secret"}`

func aifinmarketTestExecutor(t *testing.T) (*aifinmarketExecutor, *map[string]any) {
	t.Helper()

	lastArguments := map[string]any{}
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-wind", Version: "1.0"}, nil)
	for _, name := range []string{
		"get_stock_price_indicators", "get_stock_kline", "search_stocks", "get_stock_fundamentals",
		"get_fund_price_indicators", "get_fund_kline", "search_funds", "get_fund_performance",
		"get_index_price_indicators", "get_index_kline", "get_company_announcements",
		"get_financial_news", "natural_language_get_edb_data",
	} {
		name := name
		server.AddTool(
			&mcp.Tool{Name: name, Description: name + " tool", InputSchema: map[string]any{"type": "object"}},
			func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				lastArguments = map[string]any{}
				_ = json.Unmarshal(request.Params.Arguments, &lastArguments)

				return &mcp.CallToolResult{StructuredContent: map[string]any{"ok": true, "arguments": lastArguments}}, nil
			},
		)
	}
	server.AddTool(
		&mcp.Tool{Name: "echo", Description: "Echo a value.", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			lastArguments = map[string]any{}
			_ = json.Unmarshal(request.Params.Arguments, &lastArguments)

			return &mcp.CallToolResult{StructuredContent: map[string]any{"echo": lastArguments["value"]}}, nil
		},
	)
	server.AddTool(
		&mcp.Tool{Name: "fail", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "tool exploded"}}}, nil
		},
	)
	server.AddTool(
		&mcp.Tool{Name: "embedded_error", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{
				&mcp.TextContent{Text: `{"mcp_tool_error_code":500,"mcp_tool_error_msg":"backend exploded"}`},
			}}, nil
		},
	)

	httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil))
	t.Cleanup(httpServer.Close)

	executor := NewAifinmarketExecutor()
	executor.client = httpServer.Client()
	executor.origin = httpServer.URL

	return executor, &lastArguments
}

func TestAifinmarketExecutorListTools(t *testing.T) {
	t.Parallel()

	executor, _ := aifinmarketTestExecutor(t)
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "aifinmarket.list_tools",
		Credentials: aifinmarketTestCredentials,
		Input:       map[string]any{"serverType": aifinmarketStockDataServer},
	})
	if err != nil {
		t.Fatalf("list_tools: %v", err)
	}
	result, _ := out.(map[string]any)
	if result["serverType"] != aifinmarketStockDataServer {
		t.Fatalf("serverType = %#v", result["serverType"])
	}
	tools, _ := result["tools"].([]any)
	if len(tools) != 16 {
		t.Fatalf("tools = %#v", tools)
	}
	var kline map[string]any
	for _, tool := range tools {
		record, _ := tool.(map[string]any)
		if record["name"] == "get_stock_kline" {
			kline = record
		}
	}
	if kline == nil || kline["description"] != "get_stock_kline tool" {
		t.Fatalf("get_stock_kline tool = %#v", kline)
	}
	if _, ok := kline["inputSchema"].(map[string]any); !ok {
		t.Fatalf("get_stock_kline inputSchema = %#v", kline["inputSchema"])
	}
}

func TestAifinmarketExecutorNamedActions(t *testing.T) {
	t.Parallel()

	executor, lastArguments := aifinmarketTestExecutor(t)

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "aifinmarket.get_stock_kline",
		Credentials: aifinmarketTestCredentials,
		Input: map[string]any{
			"windcode":   "000001.SZ,01234.HK",
			"begin_date": "2024-01-01",
			"end_date":   "2024-02-01",
			"period":     "1d",
		},
	})
	if err != nil {
		t.Fatalf("get_stock_kline: %v", err)
	}
	if (*lastArguments)["windcode"] != "000001.SZ,1234.HK" {
		t.Fatalf("windcode = %#v", (*lastArguments)["windcode"])
	}
	if (*lastArguments)["period"] != "10" {
		t.Fatalf("period = %#v", (*lastArguments)["period"])
	}
	result, _ := out.(map[string]any)
	if payload, _ := result["result"].(map[string]any); payload["ok"] != true {
		t.Fatalf("result = %#v", result)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "aifinmarket.natural_language_get_edb_data",
		Credentials: aifinmarketTestCredentials,
		Input: map[string]any{
			"executionMode": "仅搜索",
			"question":      "CPI",
		},
	})
	if err != nil {
		t.Fatalf("natural_language_get_edb_data: %v", err)
	}
	if (*lastArguments)["executionMode"] != "search" {
		t.Fatalf("executionMode = %#v", (*lastArguments)["executionMode"])
	}

	for action, input := range map[string]map[string]any{
		"get_stock_price_indicators":    {"windcode": "000001.SZ"},
		"get_stock_kline":               {"windcode": "000001.SZ", "begin_date": "2024-01-01", "end_date": "2024-01-02"},
		"search_stocks":                 {"question": "large cap banks"},
		"get_stock_fundamentals":        {"question": "revenue"},
		"get_fund_price_indicators":     {"windcode": "159915.SZ"},
		"get_fund_kline":                {"windcode": "159915.SZ", "begin_date": "2024-01-01", "end_date": "2024-01-02"},
		"search_funds":                  {"question": "index funds"},
		"get_fund_performance":          {"question": "returns"},
		"get_index_price_indicators":    {"windcode": "000300.SH"},
		"get_index_kline":               {"windcode": "000300.SH", "begin_date": "2024-01-01", "end_date": "2024-01-02"},
		"get_company_announcements":     {"query": "annual report"},
		"get_financial_news":            {"query": "markets"},
		"natural_language_get_edb_data": {"executionMode": "search", "question": "CPI"},
	} {
		action := action
		input := input
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "aifinmarket." + action,
			Credentials: aifinmarketTestCredentials,
			Input:       input,
		}); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
	}
}

func TestAifinmarketExecutorCallTool(t *testing.T) {
	t.Parallel()

	executor, lastArguments := aifinmarketTestExecutor(t)
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "aifinmarket.call_tool",
		Credentials: aifinmarketTestCredentials,
		Input: map[string]any{
			"serverType": aifinmarketIndexDataServer,
			"toolName":   "echo",
			"arguments":  map[string]any{"value": "hello"},
		},
	})
	if err != nil {
		t.Fatalf("call_tool: %v", err)
	}
	if (*lastArguments)["value"] != "hello" {
		t.Fatalf("arguments = %#v", *lastArguments)
	}
	result, _ := out.(map[string]any)
	if payload, _ := result["result"].(map[string]any); payload["echo"] != "hello" {
		t.Fatalf("result = %#v", result)
	}
}

func TestAifinmarketExecutorInvalidInput(t *testing.T) {
	t.Parallel()

	executor, _ := aifinmarketTestExecutor(t)
	execute := func(action string, input map[string]any) error {
		t.Helper()
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Credentials: aifinmarketTestCredentials,
			Input:       input,
		})

		return err
	}

	providertest.AssertRuntimeCode(t, execute("aifinmarket.list_tools", map[string]any{"serverType": "nope"}), "invalid_input")
	providertest.AssertRuntimeCode(t, execute("aifinmarket.call_tool", map[string]any{"serverType": aifinmarketStockDataServer}), "invalid_input")
	providertest.AssertRuntimeCode(t, execute("aifinmarket.call_tool", map[string]any{
		"serverType": aifinmarketStockDataServer, "toolName": "echo", "arguments": "nope",
	}), "invalid_input")
	providertest.AssertRuntimeCode(t, execute("aifinmarket.get_stock_kline", map[string]any{
		"windcode": "000001.SZ", "begin_date": "2024-02-01", "end_date": "2024-01-01",
	}), "invalid_input")
	providertest.AssertRuntimeCode(t, execute("aifinmarket.get_stock_price_indicators", map[string]any{
		"windcode": " , ",
	}), "invalid_input")
	providertest.AssertRuntimeCode(t, execute("aifinmarket.natural_language_get_edb_data", map[string]any{
		"executionMode": "search", "question": "CPI", "beginDate": "2024-01-01",
	}), "invalid_input")
	providertest.AssertRuntimeCode(t, execute("aifinmarket.natural_language_get_edb_data", map[string]any{
		"executionMode": "search", "question": "CPI", "observation": "all", "beginDate": "2024-01-01", "endDate": "2024-02-01",
	}), "invalid_input")
	providertest.AssertRuntimeCode(t, execute("aifinmarket.natural_language_get_edb_data", map[string]any{
		"executionMode": "fetch", "question": "M0000001",
	}), "invalid_input")
	providertest.AssertRuntimeCode(t, execute("aifinmarket.unknown", map[string]any{}), "action_not_found")
}

func TestAifinmarketExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor, _ := aifinmarketTestExecutor(t)
	execute := func(toolName string) error {
		t.Helper()
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "aifinmarket.call_tool",
			Credentials: aifinmarketTestCredentials,
			Input:       map[string]any{"serverType": aifinmarketStockDataServer, "toolName": toolName},
		})

		return err
	}

	providertest.AssertRuntimeCode(t, execute("fail"), "provider_error")
	providertest.AssertRuntimeCode(t, execute("embedded_error"), "provider_error")
	providertest.AssertRuntimeCode(t, execute("missing_tool"), "provider_error")
}

func TestAifinmarketExecutorCredentialValidation(t *testing.T) {
	t.Parallel()

	executor, _ := aifinmarketTestExecutor(t)
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "aifinmarket.list_tools",
			Credentials: credentials,
			Input:       map[string]any{"serverType": aifinmarketStockDataServer},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestAifinmarketProxyAuthorizesBearer(t *testing.T) {
	t.Parallel()

	proxy := NewAifinmarketProxy()
	name, value := proxy.forward.Authorize("wind-key")
	if name != "Authorization" || value != "Bearer wind-key" {
		t.Fatalf("authorize = %s %q, want Authorization Bearer", name, value)
	}

	_, err := proxy.Proxy(context.Background(), contract.ProxyRequest{Path: "/mcp", Credentials: ""})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
}
