package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers"
)

const sellerspaceMCPEndpoint = "https://www.sellerspace.com/mcp/"

var sellerspaceToolByAction = map[string]string{
	"sellerspace.list_stores":             "get_stores",
	"sellerspace.discover_fields":         "discover_fields",
	"sellerspace.query_ads":               "query_ads",
	"sellerspace.query_products":          "query_products",
	"sellerspace.query_store_performance": "query_store_performance",
	"sellerspace.get_ad_metric_history":   "get_metric_history",
	"sellerspace.list_fba_shipments":      "query_shipments",
}

var sellerspaceApprovedTools = map[string]bool{
	"get_stores":              true,
	"discover_fields":         true,
	"query_ads":               true,
	"query_products":          true,
	"query_store_performance": true,
	"get_metric_history":      true,
	"query_shipments":         true,
	"discover_capabilities":   true,
}

type sellerspaceExecutor struct {
	client   *http.Client
	endpoint string
}

func NewSellerspaceExecutor() *sellerspaceExecutor {
	return &sellerspaceExecutor{client: http.DefaultClient, endpoint: sellerspaceMCPEndpoint}
}

func (e *sellerspaceExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action := strings.TrimPrefix(req.ActionID, "sellerspace.")
	toolName, isToolAction := sellerspaceToolByAction[req.ActionID]
	if !isToolAction && action != "list_tools" && action != "call_tool" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "SellerSpace", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	arguments := req.Input
	if arguments == nil {
		arguments = map[string]any{}
	}

	out, err := providers.MCPClient{
		Client:   e.client,
		Endpoint: e.endpoint,
		Headers:  map[string]string{auth.HeaderName: auth.HeaderValue},
		Label:    "SellerSpace",
	}.WithSession(ctx, func(session *mcp.ClientSession) (any, error) {
		if action == "list_tools" {
			tools, err := sellerspaceListTools(ctx, session)
			if err != nil {
				return nil, err
			}
			return map[string]any{"tools": tools}, nil
		}
		if action == "call_tool" {
			requested := providers.ProviderStringOrEmpty(arguments["toolName"])
			requested = strings.TrimSpace(requested)
			if !sellerspaceApprovedTools[requested] {
				return nil, contract.Errorf(contract.ErrInvalidInput, "SellerSpace MCP tool %s is not approved for read-only dynamic calls.", requested)
			}
			callArgs := map[string]any{}
			if nested, ok := arguments["arguments"].(map[string]any); ok {
				callArgs = nested
			}
			readOnly, err := sellerspaceToolIsReadOnly(ctx, session, requested)
			if err != nil {
				return nil, err
			}
			if !readOnly {
				return nil, contract.Errorf(contract.ErrInvalidInput, "SellerSpace MCP tool %s is not currently marked read-only.", requested)
			}
			result, err := sellerspaceCallTool(ctx, session, requested, callArgs)
			if err != nil {
				return nil, err
			}
			return map[string]any{"result": result}, nil
		}
		result, err := sellerspaceCallTool(ctx, session, toolName, arguments)
		if err != nil {
			return nil, err
		}
		return map[string]any{"result": result}, nil
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return out, nil
}

func sellerspaceListTools(ctx context.Context, session *mcp.ClientSession) ([]any, error) {
	tools := make([]any, 0)
	var cursor string
	for {
		params := &mcp.ListToolsParams{}
		if cursor != "" {
			params.Cursor = cursor
		}
		page, err := session.ListTools(ctx, params)
		if err != nil {
			return nil, err
		}
		for _, tool := range page.Tools {
			if !sellerspaceApprovedTools[tool.Name] || !sellerspaceReadOnlyAnnotation(tool.Annotations) {
				continue
			}
			summary := map[string]any{"name": tool.Name, "inputSchema": tool.InputSchema}
			if tool.Description != "" {
				summary["description"] = tool.Description
			}
			if tool.Annotations != nil {
				summary["annotations"] = tool.Annotations
			}
			tools = append(tools, summary)
		}
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	return tools, nil
}

func sellerspaceToolIsReadOnly(ctx context.Context, session *mcp.ClientSession, toolName string) (bool, error) {
	tools, err := sellerspaceListTools(ctx, session)
	if err != nil {
		return false, err
	}
	for _, item := range tools {
		if item.(map[string]any)["name"] == toolName {
			return true, nil
		}
	}
	return false, nil
}

func sellerspaceReadOnlyAnnotation(annotations *mcp.ToolAnnotations) bool {
	return annotations != nil && annotations.ReadOnlyHint &&
		(annotations.DestructiveHint == nil || !*annotations.DestructiveHint)
}

func sellerspaceCallTool(ctx context.Context, session *mcp.ClientSession, toolName string, arguments map[string]any) (any, error) {
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: arguments})
	if err != nil {
		return nil, err
	}
	if result.IsError {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "SellerSpace MCP tool returned an error.")
	}
	if result.StructuredContent != nil {
		return result.StructuredContent, nil
	}
	texts := make([]string, 0, len(result.Content))
	for _, content := range result.Content {
		if text, ok := content.(*mcp.TextContent); ok && strings.TrimSpace(text.Text) != "" {
			texts = append(texts, text.Text)
		}
	}
	if len(texts) == 1 {
		var value any
		if err := json.Unmarshal([]byte(texts[0]), &value); err != nil {
			return texts[0], nil
		}
		return value, nil
	}
	return result, nil
}
