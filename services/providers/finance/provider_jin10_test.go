package finance

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers/providertest"
)

const jin10TestCredentials = `{"apiKey":"secret"}`

func newJin10TestExecutor(t *testing.T) *Jin10Executor {
	t.Helper()

	server := mcp.NewServer(&mcp.Implementation{Name: "fake-jin10", Version: "1.0"}, nil)
	for _, name := range []string{
		"get_quote", "get_kline", "list_flash", "search_flash", "list_news", "search_news", "get_news", "list_calendar",
	} {
		name := name
		server.AddTool(
			&mcp.Tool{Name: name, Description: name, InputSchema: map[string]any{"type": "object"}},
			func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				args := map[string]any{}
				_ = json.Unmarshal(request.Params.Arguments, &args)
				return &mcp.CallToolResult{StructuredContent: map[string]any{"tool": name, "arguments": args}}, nil
			},
		)
	}
	server.AddResource(
		&mcp.Resource{URI: "quote://codes", Name: "codes", MIMEType: "application/json"},
		func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{
				{URI: "quote://codes", MIMEType: "application/json", Text: `{"codes":["AAPL"]}`},
			}}, nil
		},
	)

	httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		return server
	}, nil))
	t.Cleanup(httpServer.Close)

	return &Jin10Executor{Client: httpServer.Client(), Endpoint: httpServer.URL}
}

func TestJin10ToolsAndResource(t *testing.T) {
	t.Parallel()

	executor := newJin10TestExecutor(t)
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jin10.get_quote", Credentials: jin10TestCredentials,
		Input: map[string]any{"code": "AAPL"},
	})
	if err != nil {
		t.Fatalf("get_quote: %v", err)
	}
	if out.(map[string]any)["tool"] != "get_quote" {
		t.Fatalf("out = %#v", out)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jin10.get_kline", Credentials: jin10TestCredentials,
		Input: map[string]any{"code": "AAPL", "count": 10},
	})
	if err != nil || out.(map[string]any)["tool"] != "get_kline" {
		t.Fatalf("get_kline = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jin10.list_quote_codes", Credentials: jin10TestCredentials,
	})
	if err != nil {
		t.Fatalf("list_quote_codes: %v", err)
	}
	if len(out.(map[string]any)["codes"].([]any)) != 1 {
		t.Fatalf("codes = %#v", out)
	}
	for _, action := range []string{"list_flash", "search_flash", "list_news", "search_news", "get_news", "list_calendar"} {
		out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "jin10." + action, Credentials: jin10TestCredentials,
			Input: map[string]any{"keyword": "test"},
		})
		if err != nil || out.(map[string]any)["tool"] != action {
			t.Fatalf("%s = %#v, %v", action, out, err)
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

var errUpstreamSecret = errors.New("upstream rejected secret for secret")

func TestJin10ValidationCredentialAndErrors(t *testing.T) {
	t.Parallel()

	executor := newJin10TestExecutor(t)
	for _, req := range []contract.ExecuteRequest{
		{ActionID: "jin10.get_kline", Credentials: jin10TestCredentials},
		{ActionID: "jin10.get_kline", Credentials: jin10TestCredentials, Input: map[string]any{"code": "AAPL", "count": 0}},
		{ActionID: "jin10.search_news", Credentials: jin10TestCredentials},
	} {
		_, err := executor.Execute(context.Background(), req)
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "jin10.list_quote_codes", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jin10.unknown", Credentials: jin10TestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)

	bad := newJin10TestExecutor(t)
	bad.Client = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errUpstreamSecret
	})}
	_, err = bad.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jin10.list_quote_codes", Credentials: `{"apiKey":"secret"}`,
	})
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("expected redacted transport error, got %v", err)
	}
}
