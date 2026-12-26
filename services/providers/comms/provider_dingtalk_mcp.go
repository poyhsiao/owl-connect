package comms

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

var dingtalkMCP = providers.MCPToolProvider{
	Label:            "DingTalk MCP",
	Service:          "dingtalk_mcp",
	EndpointKey:      "mcpUrl",
	EndpointRequired: true,
	Actions: map[string]string{
		"dingtalk_mcp.list_tools": "list_tools",
		"dingtalk_mcp.call_tool":  "call_tool",
	},
}

type dingtalkMCPExecutor struct {
	client   *http.Client
	endpoint string
}

func NewDingtalkMCPExecutor() *dingtalkMCPExecutor {
	return &dingtalkMCPExecutor{client: http.DefaultClient}
}

func (e *dingtalkMCPExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "dingtalk_mcp.list_tools":
		return dingtalkMCP.ExecuteListTools(ctx, req, e.client, e.endpoint)
	case "dingtalk_mcp.call_tool":
		return dingtalkMCP.Execute(ctx, req, e.client, e.endpoint, nil)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}
