package productivity

import (
	"context"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers"
)

const wpsmcpEndpoint = "https://mcp-center.wps.cn/skill_hub/mcp"

var wpsmcpActions = map[string]bool{
	"wps_mcp.call_tool":                true,
	"wps_mcp.create_file_with_content": true,
	"wps_mcp.create_folder":            true,
	"wps_mcp.get_file_info":            true,
	"wps_mcp.list_files":               true,
	"wps_mcp.list_my_files":            true,
	"wps_mcp.list_tools":               true,
	"wps_mcp.read_file":                true,
	"wps_mcp.search_files":             true,
}

type WpsMcpExecutor struct {
	client   *http.Client
	endpoint string
}

func NewWpsMcpExecutor() *WpsMcpExecutor {
	return &WpsMcpExecutor{client: http.DefaultClient, endpoint: wpsmcpEndpoint}
}

func (e *WpsMcpExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !wpsmcpActions[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	_, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "WPS MCP", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(apiKey)), "bearer ") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Paste the WPS MCP API Key without the Bearer prefix")
	}
	action := strings.TrimPrefix(req.ActionID, "wps_mcp.")
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	var toolName string
	arguments := input
	if action == "call_tool" {
		toolName, err = providers.ProviderInputString(input, "toolName")
		if err != nil {
			return nil, err
		}
		arguments = map[string]any{}
		if nested, ok := input["arguments"].(map[string]any); ok {
			arguments = nested
		} else if value, exists := input["arguments"]; exists && value != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "arguments must be a JSON object.")
		}
	} else if action != "list_tools" && action != "read_category_insight_guide" {
		toolName = action
	}

	out, err := providers.MCPClient{
		Client:   e.client,
		Endpoint: e.endpoint,
		Headers:  map[string]string{"Authorization": "Bearer " + apiKey},
		Label:    "WPS MCP",
	}.WithSession(ctx, func(session *mcp.ClientSession) (any, error) {
		if action == "list_tools" {
			page, err := session.ListTools(ctx, nil)
			if err != nil {
				return nil, err
			}
			tools := make([]any, 0, len(page.Tools))
			for _, tool := range page.Tools {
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

		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: arguments})
		if err != nil {
			return nil, err
		}
		if result.IsError {
			return nil, providers.MCPToolError("WPS MCP", toolName, result)
		}
		if result.StructuredContent != nil {
			return map[string]any{"result": result.StructuredContent}, nil
		}
		return map[string]any{"result": result}, nil
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	return out, nil
}
