package productivity

import (
	"context"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers"
)

var drawioMCP = providers.MCPToolProvider{
	Label:           "draw.io MCP",
	Service:         "drawio_mcp",
	DefaultEndpoint: "https://mcp.draw.io/mcp",
	EndpointKey:     "mcpEndpoint",
	Actions: map[string]string{
		"drawio_mcp.create_diagram": "create_diagram",
		"drawio_mcp.search_shapes":  "search_shapes",
	},
}

type drawioMCPExecutor struct {
	client   *http.Client
	endpoint string
}

func NewDrawioMCPExecutor() *drawioMCPExecutor {
	return &drawioMCPExecutor{client: http.DefaultClient}
}

func (e *drawioMCPExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID == "drawio_mcp.search_shapes" {
		if _, err := providers.ProviderInputString(req.Input, "query"); err != nil {
			return nil, err
		}
	}
	return drawioMCP.Execute(ctx, req, e.client, e.endpoint, func(tool string, result *mcp.CallToolResult) (any, error) {
		texts := providers.MCPContentText(result)
		if tool == "create_diagram" {
			for _, field := range strings.Fields(texts) {
				field = strings.TrimRight(field, ".,;)]")
				if strings.HasPrefix(field, "https://") || strings.HasPrefix(field, "http://") {
					return map[string]any{"editorUrl": field, "result": providers.MCPToolResult(result)}, nil
				}
			}
			if result.StructuredContent != nil {
				if record, ok := result.StructuredContent.(map[string]any); ok {
					if url, ok := record["editorUrl"].(string); ok && url != "" {
						return map[string]any{"editorUrl": url, "result": record}, nil
					}
				}
			}
			return nil, contract.Errorf(contract.ErrProviderRequest, "draw.io MCP create_diagram response did not include an editor link.")
		}
		return providers.MCPToolResult(result), nil
	})
}
