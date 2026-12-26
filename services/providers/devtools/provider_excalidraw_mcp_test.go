package devtools

import (
	"context"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestExcalidrawMCPExecutor(t *testing.T) {
	t.Parallel()
	server := providertest.NewMCPTestServer(t, map[string]providertest.MCPTestTool{
		"read_me":     {Text: "Excalidraw guide"},
		"create_view": {Structured: map[string]any{"url": "https://excalidraw.com/#room=abc"}},
	}, nil)
	executor := NewExcalidrawMCPExecutor()
	executor.endpoint = server.URL
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "excalidraw_mcp.read_me", Credentials: `{}`})
	if err != nil || out.(map[string]any)["result"] == nil {
		t.Fatalf("read_me = %#v, %v", out, err)
	}
	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "excalidraw_mcp.create_view", Credentials: `{}`, Input: map[string]any{"elements": `[{"type":"rectangle"}]`}})
	if err != nil || out.(map[string]any)["result"].(map[string]any)["url"] != "https://excalidraw.com/#room=abc" {
		t.Fatalf("create_view = %#v, %v", out, err)
	}
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "excalidraw_mcp.create_view", Credentials: `{}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "excalidraw_mcp.unknown", Credentials: `{}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}

func TestExcalidrawMCPUpstreamError(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusBadGateway)
	})
	executor := NewExcalidrawMCPExecutor()
	executor.endpoint = server.URL
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "excalidraw_mcp.read_me", Credentials: `{}`})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
