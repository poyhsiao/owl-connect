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

const sorftimeMCPEndpoint = "https://mcp.sorftime.com/"

type sorftimeMCPExecutor struct {
	client   *http.Client
	endpoint string
}

func NewSorftimeMCPExecutor() *sorftimeMCPExecutor {
	return &sorftimeMCPExecutor{client: http.DefaultClient, endpoint: sorftimeMCPEndpoint}
}

var sorftimeMCPMetrics = map[string]string{
	"sales_volume": "SalesVolume", "sales_amount": "SalesAmount", "price": "Price",
	"rank": "Rank", "subcategory_rank": "BsrRank", "reviews": "Reviews", "rating": "Star",
}

var sorftimeMCPMatches = map[string]string{
	"semantic": "Defualt", "all_words": "TitleContainAll",
	"any_word": "TitleContainOne", "exact": "ExactTitleMatch",
}

type sorftimeMCPCallSpec struct {
	tool   string
	fields map[string]string
	// enumFields maps input field name -> conversion map for upstream values.
	enumFields map[string]map[string]string
}

var sorftimeMCPCalls = map[string]sorftimeMCPCallSpec{
	"ali1688_search_products":       {"ali1688_similar_product", map[string]string{"query": "search_name", "page": "page"}, nil},
	"ali1688_get_product":           {"ali1688_product_request", map[string]string{"productId": "product_id"}, nil},
	"ali1688_list_categories":       {"ali1688_category_tree", map[string]string{"parentId": "node_id"}, nil},
	"amazon_search_products":        {"product_search_from_name", map[string]string{"query": "name", "page": "page", "site": "amz_site"}, nil},
	"amazon_get_product":            {"product_detail", map[string]string{"productId": "asin", "site": "amz_site"}, nil},
	"amazon_get_product_trend":      {"product_trend", map[string]string{"productId": "asin", "metric": "product_trend_type", "site": "amz_site"}, map[string]map[string]string{"metric": sorftimeMCPMetrics}},
	"amazon_list_categories":        {"category_tree", map[string]string{"site": "amz_site", "parentId": "node_id"}, nil},
	"amazon_get_category_report":    {"category_report", map[string]string{"categoryId": "node_id", "site": "amz_site"}, nil},
	"amazon_list_keywords":          {"keyword_list", map[string]string{"site": "keyword_support_site", "page": "page", "minRank": "rank_min", "maxRank": "rank_max", "minSearchVolume": "search_volume_min", "maxSearchVolume": "search_volume_max"}, nil},
	"amazon_get_keyword":            {"keyword_detail", map[string]string{"keyword": "keyword", "site": "keyword_support_site"}, nil},
	"amazon_find_related_keywords":  {"keyword_extends", map[string]string{"keyword": "keyword", "site": "keyword_support_site", "page": "page"}, nil},
	"walmart_search_products":       {"walmart_product_search_from_name", map[string]string{"query": "name", "page": "page"}, nil},
	"walmart_get_product":           {"walmart_product_detail_by_product_id", map[string]string{"productId": "product_id"}, nil},
	"walmart_get_product_trend":     {"walmart_product_trend_by_product_id", map[string]string{"productId": "product_id", "metric": "trend_type", "startDate": "begin_date", "endDate": "end_date"}, map[string]map[string]string{"metric": sorftimeMCPMetrics}},
	"walmart_list_categories":       {"walmart_category_tree", map[string]string{"parentId": "node_id"}, nil},
	"walmart_get_category_report":   {"walmart_category_report_by_node_id", map[string]string{"categoryId": "node_id"}, nil},
	"walmart_list_keywords":         {"walmart_keyword_list", map[string]string{"minRank": "rank_min", "maxRank": "rank_max", "page": "page"}, nil},
	"walmart_get_keyword":           {"walmart_keyword_detail", map[string]string{"keyword": "keyword"}, nil},
	"walmart_find_related_keywords": {"walmart_keyword_extends", map[string]string{"keyword": "keyword", "page": "page"}, nil},
	"shopee_search_products":        {"shopee_product_search_from_name", map[string]string{"query": "name", "site": "site", "page": "page"}, nil},
	"shopee_get_product":            {"shopee_product_request", map[string]string{"productId": "product_id", "site": "site"}, nil},
	"shopee_get_product_trend":      {"shopee_product_trend", map[string]string{"productId": "product_id", "startDate": "query_start", "endDate": "query_end", "site": "site"}, nil},
	"shopee_list_categories":        {"shopee_category_tree", map[string]string{"site": "site", "parentId": "node_id"}, nil},
	"shopee_list_category_products": {"shopee_category_request", map[string]string{"categoryId": "node_id", "date": "query_date", "page": "page", "site": "site"}, nil},
	"shopee_list_keywords":          {"shopee_keyword_search", map[string]string{"query": "keyword", "minRank": "rank_min", "maxRank": "rank_max", "minSearchVolume": "search_volume_min", "maxSearchVolume": "search_volume_max", "page": "page", "site": "site"}, nil},
	"tiktok_search_products":        {"tiktok_similar_product", map[string]string{"query": "product_name", "page": "page", "match": "query_type", "site": "site"}, map[string]map[string]string{"match": sorftimeMCPMatches}},
	"tiktok_get_product":            {"tiktok_product_detail", map[string]string{"productId": "product_id", "site": "site"}, nil},
	"tiktok_get_product_trend":      {"tiktok_product_trend", map[string]string{"productId": "product_id", "site": "site"}, nil},
	"tiktok_list_categories":        {"tiktok_category_tree", map[string]string{"site": "site", "parentId": "node_id"}, nil},
	"tiktok_get_category_report":    {"tiktok_category_report", map[string]string{"categoryId": "node_id", "site": "site"}, nil},
	"temu_search_products":          {"temu_product_search_from_name", map[string]string{"query": "name", "site": "site", "page": "page"}, nil},
	"temu_get_product":              {"temu_product_request", map[string]string{"productId": "product_id", "site": "site"}, nil},
	"temu_get_product_trend":        {"temu_product_trend", map[string]string{"productId": "product_id", "startDate": "query_start", "endDate": "query_end", "site": "site"}, nil},
	"temu_list_categories":          {"temu_category_tree", map[string]string{"site": "site", "parentId": "node_id"}, nil},
	"temu_list_category_products":   {"temu_category_request", map[string]string{"categoryId": "node_id", "page": "page", "site": "site"}, nil},
}

func (e *sorftimeMCPExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Sorftime MCP", providers.APIKeyHeader("authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	action := strings.TrimPrefix(req.ActionID, "sorftime_mcp.")
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var toolName string
	var arguments map[string]any
	switch action {
	case "list_tools":
	case "call_tool":
		name, err := providers.ProviderInputString(input, "toolName")
		if err != nil {
			return nil, err
		}
		toolName = name
		arguments = map[string]any{}
		if raw, exists := input["arguments"]; exists && raw != nil {
			record, ok := raw.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "arguments must be a JSON object.")
			}
			arguments = record
		}
	default:
		spec, ok := sorftimeMCPCalls[action]
		if !ok {
			return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
		}
		toolName = spec.tool
		arguments = map[string]any{}
		for inputKey, upstream := range spec.fields {
			value, exists := input[inputKey]
			if !exists || value == nil {
				continue
			}
			if enums, ok := spec.enumFields[inputKey]; ok {
				text, ok := value.(string)
				if !ok {
					return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a string.", inputKey)
				}
				mapped, ok := enums[strings.TrimSpace(text)]
				if !ok {
					return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be one of the supported values.", inputKey)
				}
				arguments[upstream] = mapped
			} else {
				arguments[upstream] = value
			}
		}
	}

	out, err := providers.MCPClient{
		Client:   e.client,
		Endpoint: e.endpoint,
		Headers: map[string]string{
			"authorization": "Bearer " + secret,
			"accept":        "application/json, text/event-stream",
		},
		Label: "Sorftime MCP",
	}.WithSession(ctx, func(session *mcp.ClientSession) (any, error) {
		if action == "list_tools" {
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
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: arguments})
		if err != nil {
			return nil, err
		}
		if result.IsError {
			return nil, providers.MCPToolError("Sorftime MCP", toolName, result)
		}
		if action == "call_tool" {
			return map[string]any{"result": result}, nil
		}
		return sorftimeMCPNormalizeResult(result), nil
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return out, nil
}

func sorftimeMCPNormalizeResult(result *mcp.CallToolResult) map[string]any {
	decoded := any(result)
	if len(result.Content) == 1 {
		if text, ok := result.Content[0].(*mcp.TextContent); ok && strings.TrimSpace(text.Text) != "" {
			var value any
			if err := json.Unmarshal([]byte(text.Text), &value); err == nil {
				decoded = value
			} else {
				decoded = text.Text
			}
		}
	}
	if payload, ok := decoded.(map[string]any); ok {
		if data, exists := payload["data"]; exists {
			metadata := map[string]any{}
			for key, value := range payload {
				if key != "data" && key != "doc" {
					metadata[key] = value
				}
			}
			return map[string]any{"data": data, "fieldDescriptions": payload["doc"], "metadata": metadata}
		}
	}
	return map[string]any{"data": decoded, "fieldDescriptions": nil, "metadata": map[string]any{}}
}
