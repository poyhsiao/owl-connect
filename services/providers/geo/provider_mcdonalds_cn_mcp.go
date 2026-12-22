package geo

import (
	"context"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers"
)

const mcdonaldsCnMcpEndpoint = "https://mcp.mcd.cn"

// mcdonaldsCnMcpExecutor implements the McDonald's China MCP tool actions.
type mcdonaldsCnMcpExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMcdonaldsCnMcpExecutor() *mcdonaldsCnMcpExecutor {
	return &mcdonaldsCnMcpExecutor{client: http.DefaultClient, baseURL: mcdonaldsCnMcpEndpoint}
}

func (e *mcdonaldsCnMcpExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "McDonald's China MCP", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var run func(*mcp.ClientSession) (any, error)
	switch req.ActionID {
	case "mcdonalds_cn_mcp.list_tools":
		run = func(session *mcp.ClientSession) (any, error) {
			result, err := session.ListTools(ctx, nil)
			if err != nil {
				return nil, err
			}
			tools := make([]any, 0, len(result.Tools))
			for _, tool := range result.Tools {
				summary := map[string]any{"name": tool.Name, "inputSchema": tool.InputSchema}
				if tool.Description != "" {
					summary["description"] = tool.Description
				}
				if tool.Annotations != nil {
					summary["annotations"] = tool.Annotations
				}
				tools = append(tools, summary)
			}

			return map[string]any{"tools": tools}, nil
		}
	case "mcdonalds_cn_mcp.call_tool":
		toolName, err := providers.ProviderInputString(req.Input, "toolName")
		if err != nil {
			return nil, err
		}
		arguments := map[string]any{}
		if value, exists := req.Input["arguments"]; exists && value != nil {
			record, ok := value.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "arguments must be a JSON object.")
			}
			arguments = record
		}
		run = func(session *mcp.ClientSession) (any, error) {
			result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: arguments})
			if err != nil {
				return nil, err
			}
			if result.IsError {
				return nil, providers.MCPToolError("McDonald's China MCP", toolName, result)
			}
			if result.StructuredContent != nil {
				return map[string]any{"result": result.StructuredContent}, nil
			}

			return map[string]any{"result": result}, nil
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	return e.WithSession(ctx, auth, run)
}

func (e *mcdonaldsCnMcpExecutor) WithSession(
	ctx context.Context,
	auth providers.APIKeyAuth,
	run func(*mcp.ClientSession) (any, error),
) (any, error) {
	return providers.MCPClient{
		Client:   e.client,
		Endpoint: e.baseURL,
		Headers:  map[string]string{auth.HeaderName: auth.HeaderValue},
		Label:    "McDonald's China MCP",
	}.WithSession(ctx, run)
}
