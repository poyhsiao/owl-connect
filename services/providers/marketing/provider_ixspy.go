package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"app/services/contract"
	"app/services/providers"
)

const ixspyDefaultBaseURL = "https://open.ixspy.com"

type ixspyActionConfig struct {
	path   string
	kind   string
	method string
}

var ixspyConfigs = map[string]ixspyActionConfig{
	"get_category_resource":           {path: "/api/v1/aliexpress/category-resource", kind: "category_resource"},
	"list_category_children":          {path: "/api/v1/aliexpress/category-children", kind: "category_children"},
	"search_categories":               {path: "/api/v1/aliexpress/category-lookup", kind: "list"},
	"search_products":                 {path: "/api/v1/aliexpress/product-search", kind: "list"},
	"get_product_details":             {path: "/api/v1/aliexpress/product-detail", kind: "list"},
	"search_stores":                   {path: "/api/v1/aliexpress/store-search", kind: "list"},
	"get_store_details":               {path: "/api/v1/aliexpress/store-detail", kind: "list"},
	"get_product_sku_sales":           {path: "/api/v1/aliexpress/product-orders-sku-stat", kind: "product_statistics"},
	"get_product_shipping_stats":      {path: "/api/v1/aliexpress/product-orders-shipping-stat", kind: "product_statistics"},
	"get_product_region_sales":        {path: "/api/v1/aliexpress/product-orders-region-stat", kind: "product_statistics"},
	"get_product_trends":              {path: "/api/v1/aliexpress/product-trend-data", kind: "product_trends"},
	"get_store_category_distribution": {path: "/api/v1/aliexpress/store-category-stat", kind: "store_statistics"},
	"get_store_region_sales":          {path: "/api/v1/aliexpress/store-orders-region-stat", kind: "store_statistics"},
	"get_store_trends":                {path: "/api/v1/aliexpress/store-trend-data", kind: "store_trends"},
	"get_product_rank":                {path: "/api/v1/aliexpress/product-rank", kind: "list"},
	"get_region_product_rank":         {path: "/api/v1/aliexpress/product-rank-by-region", kind: "list"},
	"get_store_rank":                  {path: "/api/v1/aliexpress/store-rank", kind: "list"},
	"get_keyword_rank":                {path: "/api/v1/aliexpress/keyword-rank", kind: "list"},
	"list_rank_dates":                 {path: "/api/v1/aliexpress/rank-date-list", kind: "rank_dates", method: http.MethodGet},
	"research_categories":             {path: "/api/v1/aliexpress/category-research", kind: "list"},
	"get_market_insights":             {path: "/api/v1/aliexpress/market-insights", kind: "list"},
}

var ixspyKeyOverrides = map[string]string{
	"averagePriceMax": "avg_price_max", "averagePriceMin": "avg_price_min",
	"choiceTypes": "choice_type", "createdAfter": "created_time_min",
	"createdBefore": "created_time_max", "discoveredAfter": "discovered_time_start",
	"discoveredBefore": "discovered_time_end", "linkIds": "store_link_id",
	"merchantIds": "store_merchant_id", "productIds": "product_id_list",
	"sales7dMax": "sales_count_7d_max", "sales7dMin": "sales_count_7d_min",
	"updatedAfter": "updated_time_min", "updatedBefore": "updated_time_max",
}

var ixspyOrderValues = map[string]string{
	"clickRate": "click_rate", "conversionRate": "conversion_rate", "createdTime": "created_time",
	"discoveredTime": "discovered_time", "sales7d": "sales_count_7d",
	"searchGrowth": "searches_rise_index", "searchPopularity": "search_cookies_count",
	"totalFollowers": "total_followers", "totalReviews": "total_reviews", "totalSales": "total_sales",
}

var ixspyRankValues = map[string]string{
	"holidayNew": "holiday_new", "holidayNormal": "holiday_normal", "holidayRank": "holiday_rank",
	"keywordRank": "keyword_rank", "newGrowth": "new_inc", "newHot": "new_hot",
	"normalGrowth": "normal_inc", "normalHot": "normal_hot", "normalRank": "normal_rank",
}

type ixspyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewIXSPYExecutor() *ixspyExecutor {
	return &ixspyExecutor{client: http.DefaultClient, baseURL: ixspyDefaultBaseURL}
}

func (e *ixspyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "IXSPY", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	action := strings.TrimPrefix(req.ActionID, "ixspy.")
	config, ok := ixspyConfigs[action]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	method := config.method
	if method == "" {
		method = http.MethodPost
	}
	upstreamBody := ixspyUpstreamBody(action, req.Input)
	requestURL := strings.TrimRight(e.baseURL, "/") + config.path
	var body any
	headers := map[string]string{"authorization": auth.HeaderValue}
	if method == http.MethodGet {
		query := url.Values{}
		for key, value := range upstreamBody {
			if list, ok := value.([]any); ok {
				for _, item := range list {
					query.Add(key, providers.ProviderStringValue(item))
				}
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
		if len(query) > 0 {
			requestURL += "?" + query.Encode()
		}
	} else {
		body = upstreamBody
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: requestURL, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	response, err := providers.ProviderJSONObject(raw, "IXSPY")
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if errorObject, ok := response["error"].(map[string]any); ok {
		if code, ok := ixspyInt(errorObject["code"]); ok && code != 0 {
			message := providers.ProviderStringOrEmpty(errorObject["message"])
			if message == "" {
				message = "IXSPY error " + strconv.Itoa(code)
			}
			return nil, providers.ProviderRedactError(ixspyStatusError(code, message), apiKey)
		}
	}
	if status < 200 || status >= 300 {
		message := ""
		if errorObject, ok := response["error"].(map[string]any); ok {
			message = providers.ProviderStringOrEmpty(errorObject["message"])
		}
		if message == "" {
			message = http.StatusText(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	return ixspyNormalize(config.kind, response)
}

func ixspyUpstreamBody(action string, input map[string]any) map[string]any {
	out := make(map[string]any)
	for key, value := range input {
		field := ixspyKeyOverrides[key]
		if field == "" {
			field = ixspySnake(key)
		}
		if (action == "get_product_rank" || action == "get_region_product_rank") && (key == "priceMin" || key == "priceMax") {
			if key == "priceMin" {
				field = "product_price_min"
			} else {
				field = "product_price_max"
			}
		}
		switch key {
		case "hasVideo":
			if flag, ok := value.(bool); ok {
				if flag {
					value = 1
				} else {
					value = 2
				}
			}
		case "isLeaf", "styleZone":
			if flag, ok := value.(bool); ok {
				if flag {
					value = 1
				} else {
					value = 0
				}
			}
		case "orderBy":
			if text, ok := value.(string); ok {
				if mapped, ok := ixspyOrderValues[text]; ok {
					value = mapped
				}
			}
		case "rankType":
			if text, ok := value.(string); ok {
				if mapped, ok := ixspyRankValues[text]; ok {
					value = mapped
				}
			}
		}
		out[field] = value
	}
	return out
}

func ixspySnake(value string) string {
	var b strings.Builder
	for _, char := range value {
		if unicode.IsUpper(char) {
			b.WriteByte('_')
			b.WriteRune(unicode.ToLower(char))
		} else {
			b.WriteRune(char)
		}
	}
	return b.String()
}

func ixspyStatusError(code int, message string) error {
	switch code {
	case 10402, 10404, 10422:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	case 10429:
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	case 5024:
		return providers.ProviderStatusError(http.StatusPaymentRequired, message)
	case 5016:
		return providers.ProviderStatusError(http.StatusNotFound, message)
	case 409:
		return providers.ProviderStatusError(http.StatusConflict, message)
	default:
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
}

func ixspyNormalize(kind string, response map[string]any) (any, error) {
	data, ok := response["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "IXSPY response is missing data.")
	}
	credits, _ := response["credits"].(float64)
	out := map[string]any{"credits": credits}
	switch kind {
	case "category_resource":
		link, ok := data["link"].(string)
		if !ok || link == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "IXSPY category resource link is required.")
		}
		out["url"] = link
	case "category_children":
		children, _ := data["children"].([]any)
		count, ok := ixspyInt(data["count"])
		if !ok {
			count = len(children)
		}
		out["parentId"] = data["parent_id"]
		out["count"] = count
		out["categories"] = children
	case "rank_dates":
		out["rankType"] = data["rank_type"]
		dates, _ := data["date_type_list"].([]any)
		out["dateTypes"] = dates
	case "product_statistics", "store_statistics":
		field := "product_id"
		if kind == "store_statistics" {
			field = "store_merchant_id"
		}
		out["entityId"] = data[field]
		stats, _ := data["stat_data"].([]any)
		out["statistics"] = stats
	case "product_trends", "store_trends":
		field := "product_id"
		if kind == "store_trends" {
			field = "store_merchant_id"
		}
		out["entityId"] = data[field]
		out["startDate"] = providers.ProviderNullableString(data["start_date"])
		out["endDate"] = providers.ProviderNullableString(data["end_date"])
		points, _ := data["trend_data"].([]any)
		out["points"] = points
	default:
		items, _ := data["list"].([]any)
		out["items"] = items
		out["page"] = data["page"]
		out["pages"] = data["pages"]
		out["total"] = data["total"]
	}
	return out, nil
}

func ixspyInt(value any) (int, bool) {
	number, ok := value.(float64)
	if !ok || number != float64(int(number)) {
		return 0, false
	}
	return int(number), true
}
