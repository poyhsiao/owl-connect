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

func flomoTestServer(t *testing.T, toolError bool) *flomoExecutor {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-flomo", Version: "1.0"}, nil)
	var seen map[string]any
	server.AddTool(
		&mcp.Tool{Name: "memo_create", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			_ = json.Unmarshal(request.Params.Arguments, &seen)
			return &mcp.CallToolResult{StructuredContent: map[string]any{"created": true, "args": seen}}, nil
		},
	)
	server.AddTool(
		&mcp.Tool{Name: "tag_tree", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if toolError {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "bad token secret"}}}, nil
			}
			return &mcp.CallToolResult{StructuredContent: map[string]any{"tags": []any{"work"}}}, nil
		},
	)
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	httpServer := providertest.NewProviderTestServer(t, handler.ServeHTTP)
	executor := NewFlomoExecutor()
	executor.client = httpServer.Client()
	executor.endpoint = httpServer.URL

	return executor
}

func TestFlomoCustomCredentialActions(t *testing.T) {
	t.Parallel()
	executor := flomoTestServer(t, false)
	credentials := `{"token":"secret-token"}`
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "flomo.create_memo",
		Input:       map[string]any{"content": "hello", "contentType": "markdown"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("create_memo: %v", err)
	}
	args := out.(map[string]any)["args"].(map[string]any)
	if args["content"] != "hello" || args["format"] != "markdown" || args["contentType"] != nil {
		t.Fatalf("create_memo args = %#v", args)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "flomo.tag_tree",
		Input:       map[string]any{},
		Credentials: credentials,
	})
	if err != nil || out.(map[string]any)["tags"].([]any)[0] != "work" {
		t.Fatalf("tag_tree = %#v, %v", out, err)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "flomo.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, bad := range []string{"", "not-json", `{}`, `{"apiKey":"https://example.test/iwh/abc"}`} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "flomo.tag_tree", Credentials: bad})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestFlomoWebhookAndSecretRedaction(t *testing.T) {
	t.Parallel()
	executor := flomoTestServer(t, true)
	var body string
	webhook := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/iwh/abc" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var decoded map[string]any
		_ = json.NewDecoder(r.Body).Decode(&decoded)
		body = decoded["content"].(string)
		_, _ = w.Write([]byte(`{"code":0}`))
	})
	executor.webhookHost = strings.TrimPrefix(webhook.URL, "http://")

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "flomo.create_memo",
		Input:       map[string]any{"content": "memo"},
		Credentials: `{"apiKey":"https://flomoapp.com/iwh/abc"}`,
	})
	if err != nil || out.(map[string]any)["code"] != float64(0) || body != "memo" {
		t.Fatalf("webhook create_memo = %#v, %v (body=%q)", out, err, body)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "flomo.tag_tree",
		Input:       map[string]any{},
		Credentials: `{"token":"secret-token"}`,
	})
	if err == nil || strings.Contains(err.Error(), "secret-token") {
		t.Fatalf("secret redaction failed: %v", err)
	}
}
