package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers"
)

const fastmossMcpEndpoint = "https://mcp.fastmoss.com/mcp"

type fastmossMcpExecutor struct {
	client   *http.Client
	endpoint string
}

func NewFastmossMcpExecutor() *fastmossMcpExecutor {
	return &fastmossMcpExecutor{client: http.DefaultClient, endpoint: fastmossMcpEndpoint}
}

var fastmossMcpActions = map[string]bool{
	"fastmoss_mcp.ad_data_overview":                    true,
	"fastmoss_mcp.ad_search":                           true,
	"fastmoss_mcp.agency_creator_analysis":             true,
	"fastmoss_mcp.agency_product_analysis":             true,
	"fastmoss_mcp.agency_product_list":                 true,
	"fastmoss_mcp.agency_profile_overview":             true,
	"fastmoss_mcp.agency_rank_top":                     true,
	"fastmoss_mcp.agency_search":                       true,
	"fastmoss_mcp.agency_shop_analysis":                true,
	"fastmoss_mcp.call_tool":                           true,
	"fastmoss_mcp.creator_cargo_summary":               true,
	"fastmoss_mcp.creator_data_trends":                 true,
	"fastmoss_mcp.creator_fans_distribution":           true,
	"fastmoss_mcp.creator_product_list":                true,
	"fastmoss_mcp.creator_profile_overview":            true,
	"fastmoss_mcp.creator_rank_top_ecommerce":          true,
	"fastmoss_mcp.creator_rank_top_growth":             true,
	"fastmoss_mcp.creator_rank_top_potential":          true,
	"fastmoss_mcp.creator_search":                      true,
	"fastmoss_mcp.creator_video_analysis":              true,
	"fastmoss_mcp.credit_usage_summary":                true,
	"fastmoss_mcp.fastmoss_detail_url_examples":        true,
	"fastmoss_mcp.list_tools":                          true,
	"fastmoss_mcp.live_detail_analysis":                true,
	"fastmoss_mcp.live_products_list":                  true,
	"fastmoss_mcp.live_search":                         true,
	"fastmoss_mcp.market_category_analysis":            true,
	"fastmoss_mcp.market_category_author_sales_matrix": true,
	"fastmoss_mcp.market_category_ranking":             true,
	"fastmoss_mcp.product_category_info":               true,
	"fastmoss_mcp.product_creator_analysis":            true,
	"fastmoss_mcp.product_detail_info":                 true,
	"fastmoss_mcp.product_investment":                  true,
	"fastmoss_mcp.product_overview":                    true,
	"fastmoss_mcp.product_rank_new_listed":             true,
	"fastmoss_mcp.product_rank_top_selling":            true,
	"fastmoss_mcp.product_review_list":                 true,
	"fastmoss_mcp.product_sales_trend":                 true,
	"fastmoss_mcp.product_search":                      true,
	"fastmoss_mcp.product_sku":                         true,
	"fastmoss_mcp.product_video_list":                  true,
	"fastmoss_mcp.search_category_by_words":            true,
	"fastmoss_mcp.search_fastmoss_documents":           true,
	"fastmoss_mcp.shop_base_info":                      true,
	"fastmoss_mcp.shop_creator_analysis":               true,
	"fastmoss_mcp.shop_data_trends":                    true,
	"fastmoss_mcp.shop_investment_analysis":            true,
	"fastmoss_mcp.shop_live_analysis":                  true,
	"fastmoss_mcp.shop_product_analysis":               true,
	"fastmoss_mcp.shop_rank_top_selling":               true,
	"fastmoss_mcp.shop_sale_analysis":                  true,
	"fastmoss_mcp.shop_search":                         true,
	"fastmoss_mcp.shop_video_analysis":                 true,
	"fastmoss_mcp.video_data_trends":                   true,
	"fastmoss_mcp.video_detail_analysis":               true,
	"fastmoss_mcp.video_script_info":                   true,
	"fastmoss_mcp.video_search":                        true,
}

func (e *fastmossMcpExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !fastmossMcpActions[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "FastMoss MCP")
	if err != nil {
		return nil, err
	}

	toolName := strings.TrimPrefix(req.ActionID, "fastmoss_mcp.")
	arguments := map[string]any{}
	listTools := toolName == "list_tools"
	if toolName == "call_tool" {
		name, err := providers.ProviderInputString(req.Input, "toolName")
		if err != nil {
			return nil, err
		}
		toolName = name
		if value, exists := req.Input["arguments"]; exists && value != nil {
			record, ok := value.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "arguments must be a JSON object.")
			}
			arguments = record
		}
	} else if !listTools {
		if req.Input != nil {
			arguments = req.Input
		}
	}

	endpoint, err := url.Parse(e.endpoint)
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "FastMoss MCP endpoint is invalid."), secret)
	}
	query := endpoint.Query()
	query.Set("api_key", secret)
	endpoint.RawQuery = query.Encode()

	out, err := providers.MCPClient{
		Client:   e.client,
		Endpoint: endpoint.String(),
		Label:    "FastMoss MCP",
	}.WithSession(ctx, func(session *mcp.ClientSession) (any, error) {
		if listTools {
			return fastmossMcpListTools(ctx, session)
		}
		return fastmossMcpCallTool(ctx, session, toolName, arguments)
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return out, nil
}

func fastmossMcpListTools(ctx context.Context, session *mcp.ClientSession) (any, error) {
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

func fastmossMcpCallTool(ctx context.Context, session *mcp.ClientSession, toolName string, arguments map[string]any) (any, error) {
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: arguments})
	if err != nil {
		return nil, err
	}
	if result.IsError {
		return nil, providers.MCPToolError("FastMoss MCP", toolName, result)
	}
	if result.StructuredContent != nil {
		return map[string]any{"result": result.StructuredContent}, nil
	}
	return map[string]any{"result": result}, nil
}
