package geo

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers/providertest"
)

func luckinCoffeeTestExecutor(t *testing.T, handler http.HandlerFunc) *luckinCoffeeExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLuckinCoffeeExecutor()
	executor.client, executor.endpoint = server.Client(), server.URL

	return executor
}

func luckinCoffeeMCPHandler(t *testing.T, called *[]string) http.HandlerFunc {
	t.Helper()

	server := mcp.NewServer(&mcp.Implementation{Name: "fake-luckin", Version: "1.0"}, nil)
	server.AddTool(&mcp.Tool{Name: "queryShopList", InputSchema: map[string]any{"type": "object"}}, callLuckinFake(called))
	server.AddTool(&mcp.Tool{Name: "searchProductForMcp", InputSchema: map[string]any{"type": "object"}}, callLuckinFake(called))
	server.AddTool(&mcp.Tool{Name: "switchProduct", InputSchema: map[string]any{"type": "object"}}, callLuckinFake(called))
	server.AddTool(&mcp.Tool{Name: "queryProductDetailInfo", InputSchema: map[string]any{"type": "object"}}, callLuckinFake(called))
	server.AddTool(&mcp.Tool{Name: "previewOrder", InputSchema: map[string]any{"type": "object"}}, callLuckinFake(called))
	server.AddTool(&mcp.Tool{Name: "createOrder", InputSchema: map[string]any{"type": "object"}}, callLuckinFake(called))
	server.AddTool(&mcp.Tool{Name: "queryOrderDetailInfo", InputSchema: map[string]any{"type": "object"}}, callLuckinFake(called))
	server.AddTool(&mcp.Tool{Name: "cancelOrder", InputSchema: map[string]any{"type": "object"}}, callLuckinFake(called))

	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		handler.ServeHTTP(w, r)
	}
}

func callLuckinFake(called *[]string) func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		*called = append(*called, req.Params.Name)
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: `{"ok":true}`}}}, nil
	}
}

func TestLuckinCoffeeExecutorActions(t *testing.T) {
	t.Parallel()
	var called []string
	executor := luckinCoffeeTestExecutor(t, luckinCoffeeMCPHandler(t, &called))
	cases := []struct {
		action string
		input  map[string]any
		want   string
	}{
		{"luckin_coffee.queryShopList", map[string]any{"longitude": 116.4, "latitude": 39.9}, "queryShopList"},
		{"luckin_coffee.searchProductForMcp", map[string]any{"deptId": 1, "query": "latte"}, "searchProductForMcp"},
		{"luckin_coffee.switchProduct", map[string]any{"deptId": 1, "productId": 2, "skuCode": "s", "attrOperationParam": "a", "amount": 1}, "switchProduct"},
		{"luckin_coffee.queryProductDetailInfo", map[string]any{"deptId": 1, "productId": 2}, "queryProductDetailInfo"},
		{"luckin_coffee.previewOrder", map[string]any{"deptId": 1, "productList": []any{}}, "previewOrder"},
		{"luckin_coffee.createOrder", map[string]any{"deptId": 1, "productList": []any{}, "longitude": 116.4, "latitude": 39.9}, "createOrder"},
		{"luckin_coffee.queryOrderDetailInfo", map[string]any{"orderId": "o1"}, "queryOrderDetailInfo"},
		{"luckin_coffee.cancelOrder", map[string]any{"orderId": "o1"}, "cancelOrder"},
	}
	for _, test := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		})
		if err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
		if _, ok := out.(map[string]any)["ok"]; !ok {
			t.Fatalf("%s output = %#v", test.action, out)
		}
	}
	if strings.Join(called, ",") != "queryShopList,searchProductForMcp,switchProduct,queryProductDetailInfo,previewOrder,createOrder,queryOrderDetailInfo,cancelOrder" {
		t.Fatalf("called = %v", called)
	}
}

func TestLuckinCoffeeExecutorValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := luckinCoffeeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "bad", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "luckin_coffee.queryShopList", Input: map[string]any{"longitude": 1, "latitude": 2},
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, test := range []struct {
		action string
		input  map[string]any
		code   string
	}{
		{"luckin_coffee.queryShopList", nil, "invalid_input"},
		{"luckin_coffee.createOrder", map[string]any{"deptId": 1}, "invalid_input"},
		{"luckin_coffee.previewOrder", map[string]any{"deptId": 1}, "invalid_input"},
		{"luckin_coffee.cancelOrder", nil, "invalid_input"},
		{"luckin_coffee.unknown", nil, "action_not_found"},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	executor = luckinCoffeeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down secret"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "luckin_coffee.cancelOrder", Input: map[string]any{"orderId": "o1"}, Credentials: `{"apiKey":"secret"}`,
	})
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
}
