package devtools

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

var btMCP = providers.MCPToolProvider{
	Label:            "BT Panel MCP",
	Service:          "bt_mcp",
	EndpointKey:      "serverUrl",
	EndpointRequired: true,
	TokenKey:         "authorizationToken",
	Actions: map[string]string{
		"bt_mcp.list_tools": "list_tools",
		"bt_mcp.call_tool":  "call_tool",
	},
}

type btMCPExecutor struct {
	client   *http.Client
	endpoint string
}

func NewBtMCPExecutor() *btMCPExecutor {
	return &btMCPExecutor{client: http.DefaultClient}
}

func (e *btMCPExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "bt_mcp.list_tools":
		return btMCP.ExecuteListTools(ctx, req, e.client, e.endpoint)
	case "bt_mcp.call_tool":
		return btMCP.Execute(ctx, req, e.client, e.endpoint, nil)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}
