package geo

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers"
)

const luckinCoffeeMCPEndpoint = "https://gwmcp.lkcoffee.com/order/user/mcp"

// luckinCoffeeExecutor calls the Luckin Coffee MCP tools through streamable HTTP.
type luckinCoffeeExecutor struct {
	client   *http.Client
	endpoint string
}

func NewLuckinCoffeeExecutor() *luckinCoffeeExecutor {
	return &luckinCoffeeExecutor{client: http.DefaultClient, endpoint: luckinCoffeeMCPEndpoint}
}

func (e *luckinCoffeeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Luckin Coffee", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	toolName, err := luckinCoffeeValidateAction(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}

	out, err := providers.MCPClient{
		Client:   e.client,
		Endpoint: e.endpoint,
		Headers:  map[string]string{auth.HeaderName: auth.HeaderValue},
		Label:    "Luckin Coffee MCP",
		Timeout:  60 * time.Second,
	}.WithSession(ctx, func(session *mcp.ClientSession) (any, error) {
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: req.Input})
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		if result.IsError {
			return nil, providers.ProviderRedactError(providers.MCPToolError("Luckin Coffee MCP", toolName, result), secret)
		}
		if result.StructuredContent != nil {
			return result.StructuredContent, nil
		}
		if len(result.Content) == 1 {
			if text, ok := result.Content[0].(*mcp.TextContent); ok {
				var value any
				if err := json.Unmarshal([]byte(text.Text), &value); err == nil {
					return value, nil
				}
			}
		}

		return result, nil
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	return out, nil
}

func luckinCoffeeValidateAction(action string, input map[string]any) (string, error) {
	required := map[string][]string{
		"luckin_coffee.queryShopList":          {"longitude", "latitude"},
		"luckin_coffee.searchProductForMcp":    {"deptId", "query"},
		"luckin_coffee.switchProduct":          {"deptId", "productId", "skuCode", "attrOperationParam", "amount"},
		"luckin_coffee.queryProductDetailInfo": {"deptId", "productId"},
		"luckin_coffee.previewOrder":           {"deptId", "productList"},
		"luckin_coffee.createOrder":            {"deptId", "productList", "longitude", "latitude"},
		"luckin_coffee.queryOrderDetailInfo":   {"orderId"},
		"luckin_coffee.cancelOrder":            {"orderId"},
	}[action]
	if required == nil {
		return "", contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
	for _, key := range required {
		value, present := input[key]
		if !present || value == nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
		}
		switch typed := value.(type) {
		case string:
			if typed == "" {
				return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
			}
		case float64:
			if typed == 0 {
				return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
			}
		case []any:
			// Presence is required; the MCP server validates array contents.
		}
	}

	return action[len("luckin_coffee."):], nil
}
