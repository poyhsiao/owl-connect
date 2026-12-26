package marketing

import (
	"context"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers"
)

const xydcmcpEndpoint = "https://mcp.xydc.com/mcp"

var xydcmcpActions = map[string]bool{
	"xydc_mcp.call_tool":                                   true,
	"xydc_mcp.generate_category_insight_resource":          true,
	"xydc_mcp.get_asin_ad_change_trends":                   true,
	"xydc_mcp.get_asin_bsr_trends":                         true,
	"xydc_mcp.get_asin_info":                               true,
	"xydc_mcp.get_asin_info_change_trends":                 true,
	"xydc_mcp.get_asin_info_trends":                        true,
	"xydc_mcp.get_asin_keyword_count_trends":               true,
	"xydc_mcp.get_asin_keyword_rank_hourly":                true,
	"xydc_mcp.get_asin_keyword_rank_trends":                true,
	"xydc_mcp.get_asin_keyword_traffic_trends":             true,
	"xydc_mcp.get_asin_keywords":                           true,
	"xydc_mcp.get_asin_keywords_daily":                     true,
	"xydc_mcp.get_asin_keywords_monthly":                   true,
	"xydc_mcp.get_asin_order_trends":                       true,
	"xydc_mcp.get_asin_orders_last_30_days":                true,
	"xydc_mcp.get_asin_traffic":                            true,
	"xydc_mcp.get_asin_traffic_trends":                     true,
	"xydc_mcp.get_asin_traffic_trends_monthly":             true,
	"xydc_mcp.get_asin_traffic_trends_weekly":              true,
	"xydc_mcp.get_asin_variations":                         true,
	"xydc_mcp.get_category_brand_market_size":              true,
	"xydc_mcp.get_category_brand_sales_trends":             true,
	"xydc_mcp.get_category_keyword_analysis":               true,
	"xydc_mcp.get_category_keywords":                       true,
	"xydc_mcp.get_category_market_size_trends":             true,
	"xydc_mcp.get_category_new_release_opportunity_trends": true,
	"xydc_mcp.get_category_new_release_ranking":            true,
	"xydc_mcp.get_category_price_segment_trends":           true,
	"xydc_mcp.get_category_primary_asins":                  true,
	"xydc_mcp.get_category_review_analysis":                true,
	"xydc_mcp.get_category_sales_ranking":                  true,
	"xydc_mcp.get_category_seasonality":                    true,
	"xydc_mcp.get_category_surging_ranking":                true,
	"xydc_mcp.get_keyword_aba_trends":                      true,
	"xydc_mcp.get_keyword_advertising_replay":              true,
	"xydc_mcp.get_keyword_analysis_monthly":                true,
	"xydc_mcp.get_keyword_asin_analysis":                   true,
	"xydc_mcp.get_keyword_info":                            true,
	"xydc_mcp.get_multi_asin_keyword_comparison":           true,
	"xydc_mcp.get_multi_asin_keyword_comparison_monthly":   true,
	"xydc_mcp.get_parent_asin_keywords":                    true,
	"xydc_mcp.get_parent_asin_keywords_monthly":            true,
	"xydc_mcp.get_primary_asin_children":                   true,
	"xydc_mcp.list_tools":                                  true,
	"xydc_mcp.read_category_insight_guide":                 true,
	"xydc_mcp.report_missing_xiyou_capability":             true,
	"xydc_mcp.search_market_insight_categories":            true,
}

type XydcMcpExecutor struct {
	client   *http.Client
	endpoint string
}

func NewXydcMcpExecutor() *XydcMcpExecutor {
	return &XydcMcpExecutor{client: http.DefaultClient, endpoint: xydcmcpEndpoint}
}

func (e *XydcMcpExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !xydcmcpActions[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	_, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "XYDC MCP", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(apiKey)), "bearer ") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Paste the XYDC MCP API Key without the Bearer prefix")
	}
	action := strings.TrimPrefix(req.ActionID, "xydc_mcp.")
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
		Label:    "XYDC MCP",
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

		if action == "read_category_insight_guide" {
			result, err := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: "xiyou://guides/category-insight-workflow-v2"})
			if err != nil {
				return nil, err
			}
			contents := make([]any, 0, len(result.Contents))
			for _, item := range result.Contents {
				contents = append(contents, item)
			}
			return map[string]any{"contents": contents}, nil
		}

		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: arguments})
		if err != nil {
			return nil, err
		}
		if result.IsError {
			return nil, providers.MCPToolError("XYDC MCP", toolName, result)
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
