package finance

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers/providertest"
)

func tongdaxinTestServer() *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-tongdaxin", Version: "1.0"}, nil)
	annotations := &mcp.ToolAnnotations{ReadOnlyHint: true, DestructiveHint: new(false)}
	for _, name := range []string{
		"tdx_lookup_stock", "tdx_quotes", "tdx_kline", "tdx_screener", "tdx_api_data",
		"wenda_news_query", "wenda_notice_query", "wenda_report_query", "wenda_macro_query",
	} {
		server.AddTool(&mcp.Tool{Name: name, Annotations: annotations, InputSchema: map[string]any{"type": "object"}},
			func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				var arguments map[string]any
				_ = json.Unmarshal(request.Params.Arguments, &arguments)
				switch request.Params.Name {
				case "tdx_lookup_stock":
					return &mcp.CallToolResult{StructuredContent: map[string]any{
						"data": []any{map[string]any{"code": "600000", "setcode": "AG"}},
					}}, nil
				case "tdx_quotes":
					return &mcp.CallToolResult{StructuredContent: map[string]any{
						"BaseInfo": map[string]any{"code": "600000"}, "HQInfo": map[string]any{"price": 10},
						"ExtInfo": map[string]any{}, "BspInfo": []any{},
					}}, nil
				case "tdx_kline":
					return &mcp.CallToolResult{StructuredContent: map[string]any{
						"Code": "600000", "Period": "4", "Rows": []any{map[string]any{"close": 10}}, "Stats": map[string]any{},
					}}, nil
				case "tdx_screener":
					return &mcp.CallToolResult{StructuredContent: map[string]any{
						"summary": "ok", "meta": map[string]any{}, "headers": []any{"code"}, "data": []any{map[string]any{"code": "600000"}},
					}}, nil
				case "wenda_news_query":
					return &mcp.CallToolResult{StructuredContent: map[string]any{"ok": true, "query": "news", "data": []any{}}}, nil
				case "tdx_api_data":
					return &mcp.CallToolResult{StructuredContent: map[string]any{
						"response": map[string]any{"transformed": map[string]any{"fixedTag": arguments["fixedTag"]}},
					}}, nil
				default:
					return &mcp.CallToolResult{StructuredContent: map[string]any{"arguments": arguments}}, nil
				}
			})
	}
	server.AddTool(&mcp.Tool{Name: "fail", Annotations: annotations, InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "bad tool call"}}}, nil
		})
	return server
}

func tongdaxinTestExecutor(t *testing.T, server *mcp.Server) *tongdaxinExecutor {
	t.Helper()
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	httpServer := providertest.NewProviderTestServer(t, handler.ServeHTTP)
	executor := NewTongdaxinExecutor()
	executor.client, executor.endpoint = httpServer.Client(), httpServer.URL+"/mcp"
	return executor
}

func TestTongdaxinActions(t *testing.T) {
	t.Parallel()
	executor := tongdaxinTestExecutor(t, tongdaxinTestServer())
	creds := `{"apiKey":"tdx-secret"}`

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tongdaxin.list_tools", Credentials: creds})
	if err != nil {
		t.Fatalf("list_tools: %v", err)
	}
	if len(out.(map[string]any)["tools"].([]any)) != 10 {
		t.Fatalf("tools = %v", out)
	}

	cases := []struct {
		action  string
		input   map[string]any
		wantKey string
	}{
		{"tongdaxin.call_tool", map[string]any{"toolName": "wenda_macro_query", "arguments": map[string]any{"query": "GDP"}}, "result"},
		{"tongdaxin.lookup_security", map[string]any{"query": "浦发银行", "market": "A_SHARE"}, "matches"},
		{"tongdaxin.get_quotes", map[string]any{"code": "600000"}, "quote"},
		{"tongdaxin.get_kline", map[string]any{"code": "600000", "period": "DAILY", "adjustment": "FORWARD"}, "rows"},
		{"tongdaxin.screen_stocks", map[string]any{"criteria": "PE < 10"}, "data"},
		{"tongdaxin.search_news", map[string]any{"query": "news"}, "data"},
		{"tongdaxin.get_company_profile", map[string]any{"code": "600000", "section": "OVERVIEW"}, "fixedTag"},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: creds, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T", out)
			}
			if tc.wantKey == "fixedTag" {
				if record["fixedTag"] != "gsgy" {
					t.Fatalf("output = %v", record)
				}
			} else if _, ok := record[tc.wantKey]; !ok {
				t.Fatalf("missing %q in %v", tc.wantKey, record)
			}
		})
	}
}

func TestTongdaxinValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := tongdaxinTestExecutor(t, tongdaxinTestServer())
	creds := `{"apiKey":"tdx-secret"}`

	for _, credentials := range []string{"", "not-json", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tongdaxin.list_tools", Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tongdaxin.call_tool", Credentials: creds})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tongdaxin.get_company_profile", Credentials: creds, Input: map[string]any{"code": "600000", "section": "BAD"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tongdaxin.call_tool", Credentials: creds, Input: map[string]any{"toolName": "fail"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tongdaxin.unknown", Credentials: creds})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}

func TestTongdaxinUpstreamErrorRedactsSecret(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":"tdx-secret rejected"}`)
	})
	executor := NewTongdaxinExecutor()
	executor.client, executor.endpoint = server.Client(), server.URL+"/mcp"

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tongdaxin.list_tools", Credentials: `{"apiKey":"tdx-secret"}`})
	if err == nil || strings.Contains(err.Error(), "tdx-secret") {
		t.Fatalf("error = %v, want redacted", err)
	}
}
