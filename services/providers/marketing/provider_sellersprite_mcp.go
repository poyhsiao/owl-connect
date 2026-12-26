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

const sellerspriteMCPEndpoint = "https://mcp.sellersprite.com/mcp"

var sellerspriteMCPActions = map[string]bool{
	"sellersprite_mcp.aba_research_monthly":               true,
	"sellersprite_mcp.aba_research_trend":                 true,
	"sellersprite_mcp.aba_research_weekly":                true,
	"sellersprite_mcp.asin_competitor":                    true,
	"sellersprite_mcp.asin_coupon_trend":                  true,
	"sellersprite_mcp.asin_detail":                        true,
	"sellersprite_mcp.asin_detail_with_coupon_trend":      true,
	"sellersprite_mcp.asin_prediction":                    true,
	"sellersprite_mcp.asin_sales_trend":                   true,
	"sellersprite_mcp.bsr_prediction":                     true,
	"sellersprite_mcp.call_tool":                          true,
	"sellersprite_mcp.competitor_lookup":                  true,
	"sellersprite_mcp.google_trend":                       true,
	"sellersprite_mcp.keepa_info":                         true,
	"sellersprite_mcp.keyword_conversion":                 true,
	"sellersprite_mcp.keyword_miner":                      true,
	"sellersprite_mcp.keyword_order":                      true,
	"sellersprite_mcp.keyword_research":                   true,
	"sellersprite_mcp.keyword_research_trends":            true,
	"sellersprite_mcp.list_tools":                         true,
	"sellersprite_mcp.market_brand_concentration":         true,
	"sellersprite_mcp.market_ebc_distribution":            true,
	"sellersprite_mcp.market_listing_date_distribution":   true,
	"sellersprite_mcp.market_listing_trend_distribution":  true,
	"sellersprite_mcp.market_price_distribution":          true,
	"sellersprite_mcp.market_product_concentration":       true,
	"sellersprite_mcp.market_product_demand_trend":        true,
	"sellersprite_mcp.market_rating_distribution":         true,
	"sellersprite_mcp.market_ratings_count_distribution":  true,
	"sellersprite_mcp.market_research":                    true,
	"sellersprite_mcp.market_research_statistics":         true,
	"sellersprite_mcp.market_seller_concentration":        true,
	"sellersprite_mcp.market_seller_country_distribution": true,
	"sellersprite_mcp.market_seller_type_concentration":   true,
	"sellersprite_mcp.product_node":                       true,
	"sellersprite_mcp.product_research":                   true,
	"sellersprite_mcp.review":                             true,
	"sellersprite_mcp.trademark_country_list":             true,
	"sellersprite_mcp.trademark_detail":                   true,
	"sellersprite_mcp.trademark_list":                     true,
	"sellersprite_mcp.trademark_stats":                    true,
	"sellersprite_mcp.traffic_extend":                     true,
	"sellersprite_mcp.traffic_keyword":                    true,
	"sellersprite_mcp.traffic_keyword_stat":               true,
	"sellersprite_mcp.traffic_listing":                    true,
	"sellersprite_mcp.traffic_listing_stat":               true,
	"sellersprite_mcp.traffic_source":                     true,
}

type sellerspriteMCPExecutor struct {
	client   *http.Client
	endpoint string
}

func NewSellerspriteMcpExecutor() *sellerspriteMCPExecutor {
	return &sellerspriteMCPExecutor{client: http.DefaultClient, endpoint: sellerspriteMCPEndpoint}
}

func (e *sellerspriteMCPExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !sellerspriteMCPActions[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "SellerSprite MCP", providers.APIKeyHeader("secret-key", ""))
	if err != nil {
		return nil, err
	}
	action := strings.TrimPrefix(req.ActionID, "sellersprite_mcp.")
	arguments := req.Input
	if arguments == nil {
		arguments = map[string]any{}
	}

	out, err := providers.MCPClient{
		Client:   e.client,
		Endpoint: e.endpoint,
		Headers:  map[string]string{auth.HeaderName: auth.HeaderValue},
		Label:    "SellerSprite MCP",
	}.WithSession(ctx, func(session *mcp.ClientSession) (any, error) {
		if action == "list_tools" {
			tools, err := sellerspriteMCPListTools(ctx, session)
			if err != nil {
				return nil, err
			}
			return map[string]any{"tools": tools}, nil
		}
		toolName := action
		callArgs := arguments
		if action == "call_tool" {
			toolName, err = providers.ProviderInputString(arguments, "toolName")
			if err != nil {
				return nil, err
			}
			callArgs = map[string]any{}
			if nested, ok := arguments["arguments"].(map[string]any); ok {
				callArgs = nested
			}
		} else if action == "traffic_extend" {
			callArgs = make(map[string]any, len(arguments)+1)
			for key, value := range arguments {
				callArgs[key] = value
			}
			if _, ok := callArgs["queryType"]; !ok {
				callArgs["queryType"] = 2
			}
		}
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: callArgs})
		if err != nil {
			return nil, err
		}
		value, err := sellerspriteMCPNormalize(result)
		if err != nil {
			return nil, err
		}
		return map[string]any{"result": value}, nil
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return out, nil
}

func sellerspriteMCPListTools(ctx context.Context, session *mcp.ClientSession) ([]any, error) {
	result, err := session.ListTools(ctx, nil)
	if err != nil {
		return nil, err
	}
	tools := make([]any, 0, len(result.Tools))
	for _, tool := range result.Tools {
		if tool.Name == "secret_invalid" {
			continue
		}
		summary := map[string]any{"name": tool.Name, "inputSchema": tool.InputSchema}
		if tool.Description != "" {
			summary["description"] = tool.Description
		}
		if tool.Annotations != nil {
			summary["annotations"] = tool.Annotations
		}
		tools = append(tools, summary)
	}
	if len(tools) == 0 {
		return nil, &contract.RuntimeError{Code: "credential_invalid", Status: http.StatusUnauthorized, Message: "SellerSprite MCP Secret Key is invalid, expired, or inactive."}
	}
	return tools, nil
}

func sellerspriteMCPNormalize(result *mcp.CallToolResult) (any, error) {
	candidates := make([]any, 0, 1+len(result.Content))
	if result.StructuredContent != nil {
		candidates = append(candidates, result.StructuredContent)
	}
	for _, content := range result.Content {
		text, ok := content.(*mcp.TextContent)
		if !ok || strings.TrimSpace(text.Text) == "" {
			continue
		}
		var value any
		if err := json.Unmarshal([]byte(text.Text), &value); err != nil {
			continue
		}
		if nested, ok := value.(string); ok {
			var decoded any
			if err := json.Unmarshal([]byte(nested), &decoded); err == nil {
				value = decoded
			}
		}
		candidates = append(candidates, value)
	}
	for _, candidate := range candidates {
		record, ok := candidate.(map[string]any)
		if !ok {
			continue
		}
		code := strings.TrimSpace(providers.ProviderStringOrEmpty(record["code"]))
		if !strings.HasPrefix(code, "ERROR_") {
			continue
		}
		message := strings.TrimSpace(providers.ProviderStringOrEmpty(record["message"]))
		if message == "" {
			message = "SellerSprite MCP tool failed with " + code
		}
		switch code {
		case "ERROR_UNAUTHORIZED", "ERROR_SECRET_KEY", "ERROR_SECRET_KEY_INVALID", "ERROR_SECRET_KEY_OVERDUE":
			return nil, &contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: message}
		case "ERROR_VISIT_MAX", "ERROR_MAXIMUM_ACCESS_PER_MINUTE":
			return nil, &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
		case "ERROR_AUTH_ERROR":
			return nil, providers.ProviderStatusError(http.StatusForbidden, message)
		case "ERROR_PARAM":
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		default:
			return nil, providers.ProviderStatusError(http.StatusBadGateway, message)
		}
	}
	if result.StructuredContent != nil {
		return result.StructuredContent, nil
	}
	return result, nil
}
