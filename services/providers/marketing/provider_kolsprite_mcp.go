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

const kolspriteMcpEndpoint = "https://mcp.kolsprite.com/mcp"

var kolspriteMcpActions = map[string]bool{
	"kolsprite_mcp.asin_analysis_video":     true,
	"kolsprite_mcp.caption_extract_url":     true,
	"kolsprite_mcp.creator_category_list":   true,
	"kolsprite_mcp.creator_search":          true,
	"kolsprite_mcp.product_category_list":   true,
	"kolsprite_mcp.product_related_creator": true,
	"kolsprite_mcp.product_search":          true,
	"kolsprite_mcp.shop_search":             true,
	"kolsprite_mcp.video_search":            true,
}

// kolspriteMcpExecutor implements the KOLSprite MCP tool actions.
type kolspriteMcpExecutor struct {
	client   *http.Client
	endpoint string
}

func NewKolspriteMcpExecutor() *kolspriteMcpExecutor {
	return &kolspriteMcpExecutor{client: http.DefaultClient, endpoint: kolspriteMcpEndpoint}
}

func (e *kolspriteMcpExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	toolName := strings.TrimPrefix(req.ActionID, "kolsprite_mcp.")
	if !kolspriteMcpActions[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "KOLSprite MCP", providers.APIKeyHeader("secret-key", ""))
	if err != nil {
		return nil, err
	}
	arguments := req.Input
	if arguments == nil {
		arguments = map[string]any{}
	}
	if pageNum, ok := arguments["page_num"].(float64); ok {
		if pageSize, ok := arguments["page_size"].(float64); ok && pageNum*pageSize > 1000 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "page_num multiplied by page_size must not exceed 1000.")
		}
	}

	out, err := providers.MCPClient{
		Client:   e.client,
		Endpoint: e.endpoint,
		Headers:  map[string]string{auth.HeaderName: auth.HeaderValue},
		Label:    "KOLSprite MCP",
	}.WithSession(ctx, func(session *mcp.ClientSession) (any, error) {
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: arguments})
		if err != nil {
			return nil, err
		}
		if result.IsError {
			message := providers.ProviderRedactKey(providers.MCPContentText(result), secret)
			return nil, contract.Errorf(contract.ErrProviderRequest, "KOLSprite MCP tool %s returned an error: %s", toolName, message)
		}
		return result, nil
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	result, ok := out.(*mcp.CallToolResult)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "KOLSprite MCP returned an unexpected result.")
	}

	var payload any
	if result.StructuredContent != nil {
		payload = result.StructuredContent
	} else {
		for _, content := range result.Content {
			if text, ok := content.(*mcp.TextContent); ok && strings.TrimSpace(text.Text) != "" {
				if err := json.Unmarshal([]byte(text.Text), &payload); err != nil {
					return nil, providers.ProviderStatusError(http.StatusBadGateway, "KOLSprite MCP returned invalid JSON.")
				}
				break
			}
		}
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "KOLSprite MCP returned an unexpected payload.")
	}
	if code, ok := object["code"].(string); ok && code != "OK" {
		message := providers.ProviderRedactKey(kolspriteMcpString(object["message"]), secret)
		if message == "" {
			message = "Tool request failed"
		}
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "KOLSprite "+code+": "+message)
	}
	if object["success"] == false {
		message := providers.ProviderRedactKey(kolspriteMcpString(object["message"]), secret)
		if message == "" {
			message = "Tool request failed"
		}
		return nil, providers.ProviderStatusError(http.StatusBadGateway, message)
	}
	if _, ok := object["data"]; !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "KOLSprite MCP response is missing data.")
	}

	return object, nil
}

func kolspriteMcpString(value any) string {
	text, _ := value.(string)
	return text
}
