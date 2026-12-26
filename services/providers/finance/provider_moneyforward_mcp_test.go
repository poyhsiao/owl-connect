package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers/providertest"
)

const moneyforwardTestCredentials = `{"apiKey":"moneyforward-secret"}`

func newMoneyforwardTestExecutor(t *testing.T, server *mcp.Server) *moneyforwardMcpExecutor {
	t.Helper()

	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	httpServer := providertest.NewProviderTestServer(t, handler.ServeHTTP)
	executor := NewMoneyforwardMcpExecutor()
	executor.client, executor.endpoint = httpServer.Client(), httpServer.URL

	return executor
}

func moneyforwardTestServer(t *testing.T) *mcp.Server {
	t.Helper()

	server := mcp.NewServer(&mcp.Implementation{Name: "fake-moneyforward", Version: "1.0"}, nil)
	names := []string{"mfc_ca_currentOffice"}
	for _, entry := range moneyforwardTools {
		names = append(names, entry.toolName)
	}
	for _, name := range names {
		toolName := name
		server.AddTool(
			&mcp.Tool{Name: toolName, InputSchema: map[string]any{"type": "object"}},
			func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				var args map[string]any
				_ = json.Unmarshal(request.Params.Arguments, &args)
				if toolName == "mfc_ca_currentOffice" {
					return &mcp.CallToolResult{StructuredContent: map[string]any{"code": "1234-5678", "name": "Acme 株式会社"}}, nil
				}
				if _, leaked := args["expected_office_name"]; leaked {
					return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "guard field leaked"}}}, nil
				}
				return &mcp.CallToolResult{StructuredContent: map[string]any{"tool": toolName, "args": args}}, nil
			},
		)
	}
	return server
}

func TestMoneyforwardReadWriteAndListTools(t *testing.T) {
	t.Parallel()

	executor := newMoneyforwardTestExecutor(t, moneyforwardTestServer(t))

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "moneyforward_mcp.list_tools", Credentials: moneyforwardTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_tools: %v", err)
	}
	if got := len(out.(map[string]any)["tools"].([]any)); got != len(moneyforwardTools)+1 {
		t.Fatalf("tools = %d, want %d", got, len(moneyforwardTools)+1)
	}

	for _, entry := range moneyforwardTools {
		input := map[string]any{}
		if entry.requiresOfficeCode {
			input["office_code"] = "1234-5678"
		}
		if entry.isWrite {
			input["expected_office_name"] = "Acme 株式会社"
			input["journals"] = []any{map[string]any{"amount": 100}}
		}
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "moneyforward_mcp." + entry.name, Input: input, Credentials: moneyforwardTestCredentials,
		})
		if err != nil {
			t.Errorf("%s: %v", entry.name, err)
			continue
		}
		record, ok := out.(map[string]any)
		if !ok || record["tool"] != entry.toolName {
			t.Errorf("%s: payload = %#v", entry.name, out)
		}
		if _, leaked := record["args"].(map[string]any)["expected_office_name"]; leaked && entry.isWrite {
			t.Errorf("%s: guard field was forwarded", entry.name)
		}
	}
}

func TestMoneyforwardValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newMoneyforwardTestExecutor(t, moneyforwardTestServer(t))

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "moneyforward_mcp.get_accounts",
		Input:    map[string]any{"office_code": "bad"}, Credentials: moneyforwardTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "moneyforward_mcp.post_journals",
		Input:    map[string]any{"office_code": "1234-5678"}, Credentials: moneyforwardTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "moneyforward_mcp.post_journals",
		Input:       map[string]any{"office_code": "1234-5678", "expected_office_name": "Other Corp"},
		Credentials: moneyforwardTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "moneyforward_mcp.current_office", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "moneyforward_mcp.unknown", Credentials: moneyforwardTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
