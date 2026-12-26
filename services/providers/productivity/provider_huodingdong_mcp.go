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

const huodingdongMcpEndpoint = "https://mcp.huodingdong.com/mcp"

// huodingdongMcpExecutor implements Huodingdong ERP MCP tool discovery and invocation.
type huodingdongMcpExecutor struct {
	client   *http.Client
	endpoint string
}

func NewHuodingdongMcpExecutor() *huodingdongMcpExecutor {
	return &huodingdongMcpExecutor{client: http.DefaultClient, endpoint: huodingdongMcpEndpoint}
}

func (e *huodingdongMcpExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "huodingdong_mcp.list_tools" && req.ActionID != "huodingdong_mcp.call_tool" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, err := providers.ResolveAPIKey(req.Credentials, "Huodingdong ERP MCP", providers.APIKeyHeader("X-Mcp-Key", ""))
	if err != nil {
		return nil, err
	}
	switch req.ActionID {
	case "huodingdong_mcp.list_tools":
		return e.withSession(ctx, auth.HeaderValue, func(session *mcp.ClientSession) (any, error) {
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
				if tool.OutputSchema != nil {
					summary["outputSchema"] = tool.OutputSchema
				}
				tools = append(tools, summary)
			}
			return map[string]any{"tools": tools}, nil
		})
	case "huodingdong_mcp.call_tool":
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
		if toolName == "hdd_product_pricing_simulation" {
			if strings.TrimSpace(providers.ProviderOptionalString(arguments, "region")) == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "region is required for hdd_product_pricing_simulation.")
			}
		}
		return e.withSession(ctx, auth.HeaderValue, func(session *mcp.ClientSession) (any, error) {
			result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: arguments})
			if err != nil {
				return nil, err
			}
			if result.IsError {
				message := providers.MCPContentText(result)
				if strings.HasPrefix(message, "MCP error -32601:") || strings.HasPrefix(message, "MCP error -32602:") {
					return nil, contract.Errorf(contract.ErrInvalidInput, "Huodingdong ERP MCP tool %s rejected the input: %s", toolName, message)
				}
				return nil, providers.MCPToolError("Huodingdong ERP MCP", toolName, result)
			}
			if result.StructuredContent != nil {
				raw, err := json.Marshal(result.StructuredContent)
				if err == nil {
					if content, err := providers.ProviderJSONValue(raw); err == nil {
						return map[string]any{"result": content}, nil
					}
				}
				return map[string]any{"result": result.StructuredContent}, nil
			}
			return map[string]any{"result": result}, nil
		})
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *huodingdongMcpExecutor) withSession(ctx context.Context, apiKey string, run func(*mcp.ClientSession) (any, error)) (any, error) {
	out, err := providers.MCPClient{
		Client:           e.client,
		Endpoint:         e.endpoint,
		Headers:          map[string]string{"X-Mcp-Key": apiKey, "accept": "application/json, text/event-stream"},
		Label:            "Huodingdong ERP MCP",
		MaxResponseBytes: 16 << 20,
	}.WithSession(ctx, run)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	return out, nil
}
