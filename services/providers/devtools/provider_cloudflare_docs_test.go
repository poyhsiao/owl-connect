package devtools

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers/providertest"
)

type cloudflareSearchInput struct {
	Query string `json:"query"`
}

func cloudflareDocsTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-cloudflare-docs", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "search_cloudflare_documentation"},
		func(_ context.Context, _ *mcp.CallToolRequest, input cloudflareSearchInput) (*mcp.CallToolResult, map[string]any, error) {
			if input.Query == "fail" {
				return nil, nil, errors.New("tool exploded")
			}
			return nil, map[string]any{"query": input.Query}, nil
		})
	mcp.AddTool(server, &mcp.Tool{Name: "migrate_pages_to_workers_guide"},
		func(_ context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, map[string]any, error) {
			return nil, map[string]any{"guide": "ok"}, nil
		})
	httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil))
	t.Cleanup(httpServer.Close)

	return httpServer
}

func TestCloudflareDocsActions(t *testing.T) {
	t.Parallel()
	httpServer := cloudflareDocsTestServer(t)
	executor := &cloudflareDocsExecutor{client: httpServer.Client(), endpoint: httpServer.URL}

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "cloudflare_docs.search_cloudflare_documentation",
		Input:    map[string]any{"query": "workers"},
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	result, ok := out.(*mcp.CallToolResult)
	if !ok {
		t.Fatalf("out = %#v", out)
	}
	structured, _ := result.StructuredContent.(map[string]any)
	if structured["query"] != "workers" {
		t.Fatalf("structured = %#v", result.StructuredContent)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "cloudflare_docs.get_pages_to_workers_migration_guide",
		Input:    map[string]any{},
	})
	if err != nil {
		t.Fatalf("guide: %v", err)
	}
	structured, _ = out.(*mcp.CallToolResult).StructuredContent.(map[string]any)
	if structured["guide"] != "ok" {
		t.Fatalf("structured = %#v", structured)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "cloudflare_docs.search_cloudflare_documentation",
		Input:    map[string]any{"query": "fail"},
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "cloudflare_docs.search_cloudflare_documentation",
		Input:    map[string]any{},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "cloudflare_docs.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestCloudflareDocsProxySetsMCPAcceptHeader(t *testing.T) {
	t.Parallel()
	headers := NewCloudflareDocsProxy().forward.Headers("")
	if headers["accept"] != "application/json, text/event-stream" {
		t.Fatalf("headers = %#v", headers)
	}
}
