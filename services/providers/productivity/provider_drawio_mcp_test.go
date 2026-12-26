package productivity

import (
	"context"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestDrawioMCPExecutor(t *testing.T) {
	t.Parallel()
	server := providertest.NewMCPTestServer(t, map[string]providertest.MCPTestTool{
		"create_diagram": {Text: "Open https://app.diagrams.net/#Gtest in your browser"},
		"search_shapes":  {Structured: map[string]any{"shapes": []any{map[string]any{"title": "Database"}}}},
	}, nil)
	executor := NewDrawioMCPExecutor()
	executor.endpoint = server.URL
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "drawio_mcp.create_diagram", Credentials: `{}`, Input: map[string]any{"mermaid": "graph TD; A-->B"}})
	if err != nil || out.(map[string]any)["editorUrl"] != "https://app.diagrams.net/#Gtest" {
		t.Fatalf("create_diagram = %#v, %v", out, err)
	}
	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "drawio_mcp.search_shapes", Credentials: `{}`, Input: map[string]any{"query": "database", "limit": 1.0}})
	if err != nil || out.(map[string]any)["result"].(map[string]any)["shapes"] == nil {
		t.Fatalf("search_shapes = %#v, %v", out, err)
	}
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "drawio_mcp.search_shapes", Credentials: `{}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "drawio_mcp.unknown", Credentials: `{}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}

func TestDrawioMCPUpstreamError(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusBadGateway)
	})
	executor := NewDrawioMCPExecutor()
	executor.endpoint = server.URL
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "drawio_mcp.create_diagram", Credentials: `{}`})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
