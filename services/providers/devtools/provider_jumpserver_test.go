package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers/providertest"
)

func jumpServerTestServer(t *testing.T, toolError bool) (*jumpServerExecutor, string) {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-jumpserver", Version: "1.0"}, nil)
	server.AddTool(
		&mcp.Tool{Name: "assets_assets_list", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if toolError {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "token secret-abc rejected"}}}, nil
			}
			return &mcp.CallToolResult{StructuredContent: map[string]any{
				"count": 1, "results": []any{map[string]any{"name": "host-1"}}, "args": request.Params.Arguments,
			}}, nil
		},
	)
	handler := mcp.NewSSEHandler(func(r *http.Request) *mcp.Server {
		if r.Header.Get("Authorization") != "Bearer secret-abc" {
			return nil
		}
		return server
	}, nil)
	httpServer := providertest.NewProviderTestServer(t, handler.ServeHTTP)

	return NewJumpServerExecutor(), httpServer.URL + "/sse"
}

func TestJumpServerCustomCredentialActions(t *testing.T) {
	t.Setenv("OOMOL_CONNECT_ALLOW_PRIVATE_NETWORK", "1")
	executor, endpoint := jumpServerTestServer(t, false)
	credentials := `{"mcpEndpoint":"` + endpoint + `","token":"secret-abc"}`

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "jumpserver.assets_assets_list",
		Input:       map[string]any{"limit": 10, "search": "host"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("assets_assets_list: %v", err)
	}
	record := out.(map[string]any)
	if record["count"] != float64(1) || record["args"].(map[string]any)["search"] != "host" {
		t.Fatalf("result = %#v", record)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "jumpserver.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, bad := range []string{
		"", "not-json", `{"mcpEndpoint":"` + endpoint + `"}`,
		`{"mcpEndpoint":"https://user:pw@jumpserver.example/sse","token":"secret-abc"}`,
		`{"mcpEndpoint":"ftp://jumpserver.example/sse","token":"secret-abc"}`,
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "jumpserver.assets_assets_list", Credentials: bad})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestJumpServerUpstreamErrorRedaction(t *testing.T) {
	t.Setenv("OOMOL_CONNECT_ALLOW_PRIVATE_NETWORK", "1")
	executor, endpoint := jumpServerTestServer(t, true)
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "jumpserver.assets_assets_list",
		Credentials: `{"mcpEndpoint":"` + endpoint + `","token":"secret-abc"}`,
	})
	if err == nil || strings.Contains(err.Error(), "secret-abc") {
		t.Fatalf("upstream error/redaction failed: %v", err)
	}
}
