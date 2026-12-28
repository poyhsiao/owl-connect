package marketing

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

const hubspotTestCredentials = `{"accessToken":"test-secret"}`

func newHubspotTestExecutor(t *testing.T, handler http.HandlerFunc) *HubspotExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewHubspotExecutor()
	executor.client, executor.endpoint = server.Client(), server.URL
	return executor
}

func hubspotTestMCPServer(t *testing.T, fail bool) http.HandlerFunc {
	t.Helper()
	mcpServer := mcp.NewServer(&mcp.Implementation{Name: "fake-hubspot", Version: "1.0"}, nil)
	mcpServer.AddTool(
		&mcp.Tool{Name: "search_crm_objects", Description: "Sample tool.", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if fail {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "tool exploded test-secret"}}}, nil
			}
			var arguments map[string]any
			_ = json.Unmarshal(request.Params.Arguments, &arguments)
			return &mcp.CallToolResult{StructuredContent: map[string]any{"ok": true, "arguments": arguments}}, nil
		},
	)
	mcpServer.AddTool(
		&mcp.Tool{Name: "get_crm_objects", Description: "Sample tool.", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if fail {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "tool exploded test-secret"}}}, nil
			}
			var arguments map[string]any
			_ = json.Unmarshal(request.Params.Arguments, &arguments)
			return &mcp.CallToolResult{StructuredContent: map[string]any{"ok": true, "arguments": arguments}}, nil
		},
	)
	mcpServer.AddTool(
		&mcp.Tool{Name: "manage_crm_objects", Description: "Sample tool.", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if fail {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "tool exploded test-secret"}}}, nil
			}
			var arguments map[string]any
			_ = json.Unmarshal(request.Params.Arguments, &arguments)
			return &mcp.CallToolResult{StructuredContent: map[string]any{"ok": true, "arguments": arguments}}, nil
		},
	)
	mcpServer.AddTool(
		&mcp.Tool{Name: "get_properties", Description: "Sample tool.", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if fail {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "tool exploded test-secret"}}}, nil
			}
			var arguments map[string]any
			_ = json.Unmarshal(request.Params.Arguments, &arguments)
			return &mcp.CallToolResult{StructuredContent: map[string]any{"ok": true, "arguments": arguments}}, nil
		},
	)
	mcpServer.AddTool(
		&mcp.Tool{Name: "search_properties", Description: "Sample tool.", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if fail {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "tool exploded test-secret"}}}, nil
			}
			var arguments map[string]any
			_ = json.Unmarshal(request.Params.Arguments, &arguments)
			return &mcp.CallToolResult{StructuredContent: map[string]any{"ok": true, "arguments": arguments}}, nil
		},
	)
	mcpServer.AddTool(
		&mcp.Tool{Name: "search_owners", Description: "Sample tool.", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if fail {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "tool exploded test-secret"}}}, nil
			}
			var arguments map[string]any
			_ = json.Unmarshal(request.Params.Arguments, &arguments)
			return &mcp.CallToolResult{StructuredContent: map[string]any{"ok": true, "arguments": arguments}}, nil
		},
	)
	mcpServer.AddTool(
		&mcp.Tool{Name: "get_user_details", Description: "Sample tool.", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if fail {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "tool exploded test-secret"}}}, nil
			}
			var arguments map[string]any
			_ = json.Unmarshal(request.Params.Arguments, &arguments)
			return &mcp.CallToolResult{StructuredContent: map[string]any{"ok": true, "arguments": arguments}}, nil
		},
	)
	mcpServer.AddTool(
		&mcp.Tool{Name: "get_campaign_analytics", Description: "Sample tool.", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if fail {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "tool exploded test-secret"}}}, nil
			}
			var arguments map[string]any
			_ = json.Unmarshal(request.Params.Arguments, &arguments)
			return &mcp.CallToolResult{StructuredContent: map[string]any{"ok": true, "arguments": arguments}}, nil
		},
	)
	mcpServer.AddTool(
		&mcp.Tool{Name: "get_campaign_asset_metrics", Description: "Sample tool.", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if fail {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "tool exploded test-secret"}}}, nil
			}
			var arguments map[string]any
			_ = json.Unmarshal(request.Params.Arguments, &arguments)
			return &mcp.CallToolResult{StructuredContent: map[string]any{"ok": true, "arguments": arguments}}, nil
		},
	)
	mcpServer.AddTool(
		&mcp.Tool{Name: "get_campaign_asset_types", Description: "Sample tool.", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if fail {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "tool exploded test-secret"}}}, nil
			}
			var arguments map[string]any
			_ = json.Unmarshal(request.Params.Arguments, &arguments)
			return &mcp.CallToolResult{StructuredContent: map[string]any{"ok": true, "arguments": arguments}}, nil
		},
	)
	mcpServer.AddTool(
		&mcp.Tool{Name: "get_campaign_contacts_by_type", Description: "Sample tool.", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if fail {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "tool exploded test-secret"}}}, nil
			}
			var arguments map[string]any
			_ = json.Unmarshal(request.Params.Arguments, &arguments)
			return &mcp.CallToolResult{StructuredContent: map[string]any{"ok": true, "arguments": arguments}}, nil
		},
	)
	mcpServer.AddTool(
		&mcp.Tool{Name: "submit_feedback", Description: "Sample tool.", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if fail {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "tool exploded test-secret"}}}, nil
			}
			var arguments map[string]any
			_ = json.Unmarshal(request.Params.Arguments, &arguments)
			return &mcp.CallToolResult{StructuredContent: map[string]any{"ok": true, "arguments": arguments}}, nil
		},
	)
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return mcpServer }, nil)
	return func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("authorization"); got != "Bearer test-secret" && got != "Bearer minted-secret" {
			t.Errorf("unexpected bearer auth: %q", got)
		}
		handler.ServeHTTP(w, r)
	}
}

func TestHubspotActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "hubspot.get_user_details", input: map[string]any{}},
		{action: "hubspot.search_contacts", input: map[string]any{"query": "acme"}},
		{action: "hubspot.get_contact", input: map[string]any{"recordId": "101"}},
		{action: "hubspot.create_contact", input: map[string]any{"properties": map[string]any{"email": "a@b.com"}}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newHubspotTestExecutor(t, hubspotTestMCPServer(t, false))
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: hubspotTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) failed: %v", tc.action, err)
			}
			record, ok := result.(map[string]any)
			if !ok {
				t.Fatalf("Execute(%s) = %#v", tc.action, result)
			}
			if strings.HasSuffix(tc.action, ".list_tools") {
				if _, ok := record["tools"]; !ok {
					t.Fatalf("list_tools result = %#v", result)
				}
			}
		})
	}
}

func TestHubspotTokenExchange(t *testing.T) {
	t.Parallel()
	mcpHandler := hubspotTestMCPServer(t, false)
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/token" {
			if err := r.ParseForm(); err != nil || r.Form.Get("grant_type") != "client_credentials" {
				t.Errorf("unexpected token exchange form: %v", r.Form)
			}
			w.Header().Set("content-type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"minted-secret"}`))
			return
		}
		mcpHandler(w, r)
	})
	executor := NewHubspotExecutor()
	executor.client, executor.endpoint = server.Client(), server.URL
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "hubspot.get_user_details",
		Credentials: `{"clientId":"client-id","clientSecret":"client-secret","tokenUrl":"` + server.URL + `/oauth/token"}`,
	})
	if err != nil {
		t.Fatalf("token exchange Execute failed: %v", err)
	}
}

func TestHubspotValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newHubspotTestExecutor(t, hubspotTestMCPServer(t, false))

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "hubspot.get_user_details", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "hubspot.get_user_details", Credentials: `{"clientId":"cid"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "hubspot" + ".unknown", Credentials: hubspotTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	failed := newHubspotTestExecutor(t, hubspotTestMCPServer(t, true))
	_, err = failed.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hubspot.create_contact", Credentials: hubspotTestCredentials, Input: map[string]any{"properties": map[string]any{"email": "a@b.com"}},
	})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("tool error = %v", err)
	}
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
}
