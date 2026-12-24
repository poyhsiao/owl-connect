package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers"
)

const appgrowingMcpEndpoint = "https://api-appgrowing-global.youcloud.com/mcp"

// appgrowingMcpExecutor implements the AppGrowing Global MCP tool actions.
type appgrowingMcpExecutor struct {
	client   *http.Client
	endpoint string
}

func NewAppgrowingMcpExecutor() *appgrowingMcpExecutor {
	return &appgrowingMcpExecutor{client: http.DefaultClient, endpoint: appgrowingMcpEndpoint}
}

func (e *appgrowingMcpExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "AppGrowing Global MCP", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "appgrowing_mcp.list_tools":
		return e.withSession(ctx, auth, func(session *mcp.ClientSession) (any, error) {
			return appgrowingMcpListTools(ctx, session)
		})
	case "appgrowing_mcp.call_tool":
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

		return e.withSession(ctx, auth, func(session *mcp.ClientSession) (any, error) {
			return appgrowingMcpCallTool(ctx, session, toolName, arguments)
		})
	case "appgrowing_mcp.filterOptions",
		"appgrowing_mcp.creativeResourceUrl",
		"appgrowing_mcp.searchAdCreatives",
		"appgrowing_mcp.creativeSellingPointTrends",
		"appgrowing_mcp.creativeAIAnalysisData":
		if req.ActionID == "appgrowing_mcp.creativeAIAnalysisData" {
			if err := appgrowingValidateAnalysisInput(req.Input); err != nil {
				return nil, err
			}
		}
		toolName := strings.TrimPrefix(req.ActionID, "appgrowing_mcp.")
		arguments := req.Input
		if arguments == nil {
			arguments = map[string]any{}
		}

		return e.withSession(ctx, auth, func(session *mcp.ClientSession) (any, error) {
			return appgrowingMcpCallTool(ctx, session, toolName, arguments)
		})
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *appgrowingMcpExecutor) withSession(
	ctx context.Context,
	auth providers.APIKeyAuth,
	run func(*mcp.ClientSession) (any, error),
) (any, error) {
	return providers.MCPClient{
		Client:   e.client,
		Endpoint: e.endpoint,
		Headers: map[string]string{
			auth.HeaderName:   auth.HeaderValue,
			"accept-language": "en",
		},
		Label: "AppGrowing Global MCP",
	}.WithSession(ctx, run)
}

func appgrowingMcpListTools(ctx context.Context, session *mcp.ClientSession) (any, error) {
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

func appgrowingMcpCallTool(ctx context.Context, session *mcp.ClientSession, toolName string, arguments map[string]any) (any, error) {
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: arguments})
	if err != nil {
		return nil, err
	}
	if result.IsError {
		message := providers.MCPContentText(result)
		if strings.HasPrefix(message, "MCP error -32601:") || strings.HasPrefix(message, "MCP error -32602:") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "AppGrowing Global MCP tool %s rejected the input: %s", toolName, message)
		}

		return nil, providers.MCPToolError("AppGrowing Global MCP", toolName, result)
	}
	if result.StructuredContent != nil {
		return map[string]any{"result": result.StructuredContent}, nil
	}

	return map[string]any{"result": result}, nil
}

func appgrowingValidateAnalysisInput(input map[string]any) error {
	ids, ok := appgrowingArrayLength(input["ids"])
	if !ok {
		return contract.Errorf(contract.ErrInvalidInput, "ids must be an array.")
	}
	formats, ok := appgrowingArrayLength(input["format"])
	if !ok {
		return contract.Errorf(contract.ErrInvalidInput, "format must be an array.")
	}
	if ids != formats {
		return contract.Errorf(contract.ErrInvalidInput, "ids and format must have the same length")
	}

	return nil
}

func appgrowingArrayLength(value any) (int, bool) {
	switch typed := value.(type) {
	case []any:
		return len(typed), true
	case []string:
		return len(typed), true
	case []int:
		return len(typed), true
	default:
		return 0, false
	}
}

// appgrowingMcpProxy forwards caller requests to the official MCP endpoint
// with the stored key.
type appgrowingMcpProxy struct {
	forward *providers.HTTPProxyExecutor
	origin  string
}

func NewAppgrowingMcpProxy() *appgrowingMcpProxy {
	forward := providers.NewHTTPProxyExecutor()
	forward.Authorize = func(apiKey string) (string, string) { return "Authorization", "Bearer " + apiKey }
	forward.Headers = func(string) map[string]string {
		return map[string]string{
			"accept":          "application/json, text/event-stream",
			"content-type":    "application/json",
			"accept-language": "en",
		}
	}

	return &appgrowingMcpProxy{
		forward: forward,
		origin:  strings.TrimSuffix(appgrowingMcpEndpoint, "/mcp"),
	}
}

func (p *appgrowingMcpProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	if strings.TrimSuffix(req.Path, "/") != "/mcp" || len(req.Query) > 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "AppGrowing proxy only supports the official /mcp endpoint without query parameters")
	}
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "AppGrowing Global MCP")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.origin, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The AppGrowing Global MCP Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
