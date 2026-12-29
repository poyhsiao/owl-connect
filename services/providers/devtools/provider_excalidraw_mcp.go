package devtools

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

var excalidrawMCP = providers.MCPToolProvider{
	Label:           "Excalidraw MCP",
	Service:         "excalidraw_mcp",
	DefaultEndpoint: "https://mcp.excalidraw.com",
	EndpointKey:     "mcpEndpoint",
	Actions: map[string]string{
		"excalidraw_mcp.read_me":     "read_me",
		"excalidraw_mcp.create_view": "create_view",
	},
}

type excalidrawMCPExecutor struct {
	client   *http.Client
	endpoint string
}

func NewExcalidrawMCPExecutor() *excalidrawMCPExecutor {
	return &excalidrawMCPExecutor{client: http.DefaultClient}
}

func (e *excalidrawMCPExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID == "excalidraw_mcp.create_view" {
		if _, err := providers.ProviderInputString(req.Input, "elements"); err != nil {
			return nil, err
		}
	}
	return excalidrawMCP.Execute(ctx, req, e.client, e.endpoint, nil)
}
