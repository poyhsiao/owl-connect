package finance

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers"
)

const yingmiMCPEndpoint = "https://stargate.yingmi.com/mcp/v2"

// YingmiMCPExecutor calls the Yingmi hosted MCP server over streamable HTTP.
type YingmiMCPExecutor struct {
	client  *http.Client
	baseURL string
}

func NewYingmiMCPExecutor() *YingmiMCPExecutor {
	return &YingmiMCPExecutor{client: http.DefaultClient, baseURL: yingmiMCPEndpoint}
}

func (e *YingmiMCPExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "yingmi_mcp.list_tools" && req.ActionID != "yingmi_mcp.call_tool" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	_, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "Yingmi MCP", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	var toolName string
	var arguments map[string]any
	if req.ActionID == "yingmi_mcp.call_tool" {
		toolName, err = providers.ProviderInputString(req.Input, "toolName")
		if err != nil {
			return nil, err
		}
		if value, ok := req.Input["arguments"]; ok && value != nil {
			record, ok := value.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "arguments must be an object.")
			}
			arguments = record
		} else {
			arguments = map[string]any{}
		}
	}

	out, err := providers.MCPClient{
		Client:   e.client,
		Endpoint: e.baseURL,
		Headers:  map[string]string{"x-api-key": apiKey},
		Label:    "Yingmi MCP",
	}.WithSession(ctx, func(session *mcp.ClientSession) (any, error) {
		if req.ActionID == "yingmi_mcp.list_tools" {
			result, err := session.ListTools(ctx, &mcp.ListToolsParams{})
			if err != nil {
				return nil, err
			}
			return map[string]any{"tools": yingmiMCPValue(result.Tools)}, nil
		}
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: arguments})
		if err != nil {
			return nil, err
		}
		if result.IsError {
			return nil, providers.MCPToolError("Yingmi MCP", toolName, result)
		}
		if result.StructuredContent != nil {
			return map[string]any{"result": result.StructuredContent}, nil
		}
		return map[string]any{"result": yingmiMCPValue(result)}, nil
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	return out, nil
}

func yingmiMCPValue(value any) any {
	raw, err := json.Marshal(value)
	if err != nil {
		return value
	}
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return value
	}
	return decoded
}
