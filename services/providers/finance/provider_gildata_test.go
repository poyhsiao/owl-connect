package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers/providertest"
)

func gildataTestExecutor(t *testing.T) (*gildataExecutor, *map[string]any) {
	t.Helper()
	var mu sync.Mutex
	lastArguments := map[string]any{}
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-gildata", Version: "1.0"}, nil)
	for _, name := range []string{
		"FinQuery", "StockMultipleFactorFilter", "FundMultipleFactorFilter",
		"MacroIndustryData", "FinancialResearchReport", "echo", "fail",
	} {
		name := name
		server.AddTool(
			&mcp.Tool{Name: name, Description: name + " tool", InputSchema: map[string]any{
				"type": "object", "properties": map[string]any{"query": map[string]any{"type": "string"}},
			}},
			func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				args := map[string]any{}
				_ = json.Unmarshal(request.Params.Arguments, &args)
				mu.Lock()
				lastArguments = args
				mu.Unlock()
				if name == "fail" {
					return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "tool exploded gildata-secret"}}}, nil
				}
				return &mcp.CallToolResult{StructuredContent: map[string]any{"tool": name, "arguments": args}}, nil
			},
		)
	}
	httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil))
	t.Cleanup(httpServer.Close)
	executor := NewGildataExecutor()
	executor.client = httpServer.Client()
	executor.origin = httpServer.URL
	return executor, &lastArguments
}

func TestGildataActions(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"gildata-secret"}`

	t.Run("list tools", func(t *testing.T) {
		t.Parallel()
		executor, _ := gildataTestExecutor(t)
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gildata.list_tools", Credentials: credentials, Input: map[string]any{"serverType": "tool"},
		})
		if err != nil {
			t.Fatalf("list_tools: %v", err)
		}
		result := out.(map[string]any)
		if result["serverType"] != "tool" || len(result["tools"].([]any)) < 4 {
			t.Fatalf("list_tools = %#v", result)
		}
	})

	t.Run("call tool", func(t *testing.T) {
		t.Parallel()
		executor, lastArgs := gildataTestExecutor(t)
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gildata.call_tool", Credentials: credentials,
			Input: map[string]any{"serverType": "tool", "toolName": "echo", "arguments": map[string]any{"value": "hi"}},
		})
		if err != nil {
			t.Fatalf("call_tool: %v", err)
		}
		if out.(map[string]any)["result"].(map[string]any)["tool"] != "echo" {
			t.Fatalf("result = %#v", out)
		}
		if (*lastArgs)["value"] != "hi" {
			t.Fatalf("arguments = %#v", *lastArgs)
		}
	})

	t.Run("curated actions", func(t *testing.T) {
		t.Parallel()
		executor, lastArgs := gildataTestExecutor(t)
		cases := []struct {
			action string
			input  map[string]any
			tool   string
		}{
			{"gildata.query_financial_data", map[string]any{"query": "revenue"}, "FinQuery"},
			{"gildata.screen_stocks", map[string]any{"criteria": "PE<10"}, "StockMultipleFactorFilter"},
			{"gildata.get_stock_overview", map[string]any{"security": "600519.SH"}, "FinQuery"},
			{"gildata.compare_stocks", map[string]any{"securities": []any{"600519.SH", "000858.SZ"}}, "FinQuery"},
			{"gildata.get_company_news_and_announcements", map[string]any{"security": "600519.SH", "startDate": "2026-01-01", "endDate": "2026-02-01"}, "FinQuery"},
			{"gildata.get_macro_data", map[string]any{"query": "CPI"}, "MacroIndustryData"},
			{"gildata.search_research_reports", map[string]any{"query": "AI"}, "FinancialResearchReport"},
			{"gildata.screen_funds", map[string]any{"criteria": "return>10"}, "FundMultipleFactorFilter"},
		}
		for _, tc := range cases {
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: credentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			result := out.(map[string]any)["result"].(map[string]any)
			if result["tool"] != tc.tool {
				t.Fatalf("%s: tool = %#v, want %s", tc.action, result, tc.tool)
			}
			query, _ := (*lastArgs)["query"].(string)
			if query == "" {
				t.Fatalf("%s: missing query in arguments %#v", tc.action, *lastArgs)
			}
		}
	})
}

func TestGildataErrors(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"gildata-secret"}`

	t.Run("input validation", func(t *testing.T) {
		t.Parallel()
		executor := NewGildataExecutor()
		for _, tc := range []struct {
			action string
			input  map[string]any
		}{
			{"gildata.list_tools", map[string]any{"serverType": "unknown"}},
			{"gildata.call_tool", map[string]any{"toolName": "echo"}},
			{"gildata.query_financial_data", map[string]any{}},
			{"gildata.compare_stocks", map[string]any{}},
			{"gildata.get_stock_overview", map[string]any{"startDate": "2026-05-01", "endDate": "2026-01-01"}},
			{"gildata.unknown", map[string]any{}},
		} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: tc.action, Credentials: credentials, Input: tc.input})
			if tc.action == "gildata.unknown" {
				providertest.AssertRuntimeCode(t, err, "action_not_found")
			} else {
				providertest.AssertRuntimeCode(t, err, "invalid_input")
			}
		}
	})

	t.Run("credential errors", func(t *testing.T) {
		t.Parallel()
		executor := NewGildataExecutor()
		for _, cred := range []string{"", "not-json", `{"apiKey":""}`} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "gildata.list_tools", Credentials: cred, Input: map[string]any{"serverType": "tool"},
			})
			providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
		}
	})

	t.Run("upstream errors and secret redaction", func(t *testing.T) {
		t.Parallel()
		executor, _ := gildataTestExecutor(t)
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gildata.call_tool", Credentials: credentials,
			Input: map[string]any{"serverType": "tool", "toolName": "fail", "arguments": map[string]any{}},
		})
		if err == nil || strings.Contains(err.Error(), "gildata-secret") {
			t.Fatalf("expected redacted error, got %v", err)
		}

		unauthorized := gildataTestExecutorWithStatus(t, http.StatusUnauthorized)
		_, err = unauthorized.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gildata.list_tools", Credentials: credentials, Input: map[string]any{"serverType": "tool"},
		})
		if err == nil || strings.Contains(err.Error(), "gildata-secret") {
			t.Fatalf("expected redacted 401 error, got %v", err)
		}
		providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	})
}

func gildataTestExecutorWithStatus(t *testing.T, status int) *gildataExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"error":"token gildata-secret rejected"}`))
	})
	executor := NewGildataExecutor()
	executor.origin = server.URL
	return executor
}
