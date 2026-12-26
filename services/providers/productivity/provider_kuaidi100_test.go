package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers/providertest"
)

func kuaidi100TestExecutor(t *testing.T, server *mcp.Server) *kuaidi100Executor {
	t.Helper()

	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	httpServer := providertest.NewProviderTestServer(t, handler.ServeHTTP)
	executor := NewKuaidi100Executor()
	executor.client, executor.endpoint = httpServer.Client(), httpServer.URL

	return executor
}

func kuaidi100TestServer(t *testing.T, calls *map[string]map[string]any) *mcp.Server {
	t.Helper()

	server := mcp.NewServer(&mcp.Implementation{Name: "fake-kuaidi100", Version: "1.0"}, nil)
	for _, name := range []string{
		"query_trace", "auto_number", "estimate_time", "estimate_time_with_logistic",
		"estimate_price", "order_price", "create_order", "query_order", "cancel_order",
	} {
		toolName := name
		server.AddTool(
			&mcp.Tool{Name: toolName, InputSchema: map[string]any{"type": "object"}},
			func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				var args map[string]any
				_ = json.Unmarshal(request.Params.Arguments, &args)
				(*calls)[toolName] = args
				if toolName == "cancel_order" && args["orderId"] == "bad" {
					return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "bad-secret-123"}}}, nil
				}
				return &mcp.CallToolResult{StructuredContent: map[string]any{"tool": toolName, "ok": true}}, nil
			},
		)
	}

	return server
}

func TestKuaidi100Executor(t *testing.T) {
	t.Parallel()

	calls := map[string]map[string]any{}
	executor := kuaidi100TestExecutor(t, kuaidi100TestServer(t, &calls))
	credentials := `{"apiKey":"bad-secret-123"}`

	for _, tc := range []struct {
		action, tool string
		input        map[string]any
		want         map[string]any
	}{
		{"kuaidi100.query_trace", "query_trace", map[string]any{"trackingNumber": "YT123", "phone": "13800000000"}, map[string]any{"kuaidiNum": "YT123", "phone": "13800000000", "responseFormat": "json"}},
		{"kuaidi100.auto_number", "auto_number", map[string]any{"trackingNumber": "YT123"}, map[string]any{"kuaidiNum": "YT123", "responseFormat": "json"}},
		{"kuaidi100.estimate_time", "estimate_time", map[string]any{"carrier": "yuantong", "origin": "Shanghai", "destination": "Beijing"}, map[string]any{"kuaidicom": "yuantong", "from": "Shanghai", "to": "Beijing", "responseFormat": "json"}},
		{"kuaidi100.estimate_time_with_logistic", "estimate_time_with_logistic", map[string]any{"carrier": "yuantong", "origin": "Shanghai", "destination": "Beijing", "trajectory": []any{map[string]any{"time": "2026-01-01"}}}, map[string]any{"kuaidicom": "yuantong", "from": "Shanghai", "to": "Beijing", "responseFormat": "json"}},
		{"kuaidi100.estimate_price", "estimate_price", map[string]any{"carrier": "yuantong", "senderAddress": "Shanghai", "recipientAddress": "Beijing", "weightKg": float64(2)}, map[string]any{"kuaidicom": "yuantong", "sendAddr": "Shanghai", "recAddr": "Beijing", "weight": "2", "responseFormat": "json"}},
		{"kuaidi100.order_price", "order_price", map[string]any{"senderAddress": "Shanghai", "recipientAddress": "Beijing", "weightKg": float64(2)}, map[string]any{"sendManPrintAddr": "Shanghai", "recManPrintAddr": "Beijing", "weight": "2", "responseFormat": "json"}},
		{"kuaidi100.create_order", "create_order", map[string]any{
			"carrier": "yuantong", "itemName": "books",
			"sender":    map[string]any{"name": "A", "mobile": "13800000000", "address": "Shanghai"},
			"recipient": map[string]any{"name": "B", "mobile": "13900000000", "address": "Beijing"},
		}, map[string]any{"kuaidicom": "yuantong", "cargo": "books", "sendManName": "A", "recManName": "B", "responseFormat": "json"}},
		{"kuaidi100.query_order", "query_order", map[string]any{"orderId": "o1", "includeTracking": true}, map[string]any{"orderId": "o1", "includeTrace": "true", "responseFormat": "json"}},
		{"kuaidi100.cancel_order", "cancel_order", map[string]any{"orderId": "o1", "reason": "duplicate"}, map[string]any{"orderId": "o1", "cancelMsg": "duplicate", "responseFormat": "json"}},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if result, ok := out.(map[string]any); !ok || result["tool"] != tc.tool {
			t.Fatalf("%s out = %#v", tc.action, out)
		}
		args := calls[tc.tool]
		for key, want := range tc.want {
			if args[key] != want {
				t.Fatalf("%s args[%s] = %#v, want %#v", tc.action, key, args[key], want)
			}
		}
		if args["key"] != nil && args["key"] != "bad-secret-123" {
			t.Fatalf("%s key = %#v", tc.action, args["key"])
		}
	}

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"kuaidi100.query_trace", nil},
		{"kuaidi100.create_order", map[string]any{"carrier": "yuantong"}},
		{"kuaidi100.cancel_order", map[string]any{"orderId": "bad"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kuaidi100.cancel_order", Credentials: credentials,
		Input: map[string]any{"orderId": "bad", "reason": "duplicate"},
	})
	if err == nil || strings.Contains(err.Error(), "bad-secret-123") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted tool error, got %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "kuaidi100.query_trace"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kuaidi100.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
