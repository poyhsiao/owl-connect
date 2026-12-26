package marketing

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const sorftimeAPIBaseURL = "https://cli.sorftime.com/api/"

type sorftimeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSorftimeExecutor() *sorftimeExecutor {
	return &sorftimeExecutor{client: http.DefaultClient, baseURL: sorftimeAPIBaseURL}
}

var sorftimeEndpoints = map[string]string{
	"get_product_details":                     "ProductRequest",
	"search_products_by_name":                 "ProductSearchFromName",
	"search_categories_by_name":               "CategorySearchFromName",
	"get_category_best_sellers":               "CategoryRequest",
	"get_category_trend":                      "CategoryTrend",
	"get_keyword_details":                     "KeywordRequest",
	"extend_keywords":                         "KeywordExtends",
	"reverse_lookup_asin_keywords":            "ASINRequestKeyword",
	"get_credit_balance":                      "CoinQuery",
	"list_credit_usage":                       "CoinStream",
	"get_request_usage":                       "RequestStreamMonth",
	"search_products":                         "ProductSearch",
	"get_asin_sales_history":                  "AsinSalesVolume",
	"get_product_variations":                  "ProductVariations",
	"get_product_review_summary":              "ProductCustomersSay",
	"list_product_reviews":                    "ProductReviewsQuery",
	"list_category_products":                  "CategoryProducts",
	"search_keywords":                         "KeywordQuery",
	"get_keyword_search_results":              "KeywordSearchResults",
	"get_keyword_search_result_trend":         "KeywordSearchResultTrend",
	"reverse_lookup_category_keywords":        "CategoryRequestKeyword",
	"get_keyword_product_rankings":            "KeywordProductRanking",
	"get_asin_keyword_rankings":               "ASINKeywordRanking",
	"get_walmart_category_report":             "CategoryRequest",
	"get_walmart_product_details":             "ProductRequest",
	"get_walmart_product_trend":               "ProductTrendRequest",
	"get_walmart_product_sales_history":       "ProductSalesVolume",
	"search_walmart_keywords":                 "KeywordQuery",
	"search_walmart_keywords_by_name":         "KeywordSearchFromName",
	"get_walmart_keyword_search_results":      "KeywordSearchResults",
	"get_walmart_keyword_details":             "KeywordRequest",
	"reverse_lookup_walmart_product_keywords": "ProductRequestKeyword",
	"extend_walmart_keywords":                 "KeywordExtends",
}

var sorftimeBodyFields = map[string]map[string]string{
	"get_product_details":         {"asin": "ASIN", "trend": "Trend", "query_trend_start_date": "QueryTrendStartDt", "query_trend_end_date": "QueryTrendEndDt"},
	"get_walmart_category_report": {"node_path": "nodePath"},
	"get_walmart_product_details": {"product_id": "productId"},
	"get_walmart_product_trend":   {"product_id": "productId"},
	"get_walmart_product_sales_history": {"product_id": "productId", "query_start_date": "queryDate",
		"query_end_date": "queryEndDate", "page_index": "pageIndex"},
	"search_walmart_keywords_by_name":         {"name": "name"},
	"get_walmart_keyword_search_results":      {"keyword": "keyword", "page_index": "pageIndex", "page_size": "pageSize"},
	"extend_walmart_keywords":                 {"keyword": "keyword", "page_index": "pageIndex", "page_size": "pageSize"},
	"get_walmart_keyword_details":             {"keyword": "keyword"},
	"reverse_lookup_walmart_product_keywords": {"product_id": "productId", "page_index": "pageIndex", "page_size": "pageSize"},
	"search_products_by_name":                 {"name": "Name", "page_index": "PageIndex"},
	"search_categories_by_name":               {"name": "Name"},
	"get_category_best_sellers":               {"node_id": "NodeId", "query_start": "QueryStart", "query_date": "QueryDate"},
	"get_category_trend":                      {"node_id": "NodeId", "trend_index": "TrendIndex"},
	"get_keyword_details":                     {"keyword": "Keyword"},
	"extend_keywords":                         {"keyword": "Keyword", "page_index": "PageIndex", "page_size": "PageSize"},
	"reverse_lookup_asin_keywords":            {"asin": "ASIN", "page_index": "PageIndex", "page_size": "PageSize"},
	"get_credit_balance":                      {},
	"get_request_usage":                       {},
	"list_credit_usage":                       {"page_index": "PageIndex", "page_size": "PageSize"},
	"search_products": {
		"query_month": "QueryMonth", "page": "Page", "asin": "ASIN", "node_id": "NodeId", "brand": "Brand",
		"seller_name": "SellerName", "seller_id": "SellerId", "keyword": "Keyword", "attribute_name": "AttributeName",
		"shipping_type": "ShippingType", "price_min": "PriceRangeMin", "price_max": "PriceRangeMax",
		"monthly_sales_min": "MonthSaleVolumeRangeMin", "monthly_sales_max": "MonthSaleVolumeRangeMax",
		"listed_from": "OnlineDateRangeMin", "listed_to": "OnlineDateRangeMax",
		"rating_min": "StarRangeMin", "rating_max": "StarRangeMax",
		"reviews_min": "CommentCountRangeMin", "reviews_max": "CommentCountRangeMax",
		"subcategory_rank_min": "SubCategoryRankRangeMin", "subcategory_rank_max": "SubCategoryRankRangeMax",
		"variation_count_min": "VariationCountRangeMin", "variation_count_max": "VariationCountRangeMax",
		"category_rank_min": "CategoryRankRangeMin", "category_rank_max": "CategoryRankRangeMax",
	},
	"get_asin_sales_history":           {"asin": "ASIN", "page": "Page", "query_start_date": "QueryDate", "query_end_date": "QueryEndDate"},
	"get_product_variations":           {"asin": "Asin", "page_index": "PageIndex", "include_sales_volume": "IsSalesVolume"},
	"get_product_review_summary":       {"asin": "Asin"},
	"list_product_reviews":             {"asin": "ASIN", "query_start_date": "Querystartdt", "page_index": "PageIndex"},
	"list_category_products":           {"node_id": "NodeId", "page": "Page", "range": "Range"},
	"get_keyword_search_result_trend":  {"keyword": "Keyword", "query_start": "QueryStart", "query_end": "QueryEnd"},
	"reverse_lookup_category_keywords": {"node_id": "Nodeid", "page_index": "PageIndex", "page_size": "PageSize"},
	"get_keyword_product_rankings":     {"keyword": "Keyword", "month": "Month", "page": "Page"},
	"get_asin_keyword_rankings": {
		"keyword": "Keyword", "asin": "ASIN", "query_start": "QueryStart", "query_end": "QueryEnd", "page": "Page",
	},
	"get_keyword_search_results": {"keyword": "Keyword", "page_index": "PageIndex", "page_size": "PageSize"},
}

func (e *sorftimeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Sorftime", providers.APIKeyHeader("authorization", "BasicAuth "))
	if err != nil {
		return nil, err
	}
	action := strings.TrimPrefix(req.ActionID, "sorftime.")
	endpoint, ok := sorftimeEndpoints[action]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	input := sorftimeNormalize(req.Input)
	if err := sorftimeValidate(action, input); err != nil {
		return nil, err
	}
	domain := sorftimeInt(input, "domain", 1)
	if strings.Contains(action, "walmart") {
		domain = 21
	}
	body := sorftimeBuildBody(action, input)
	rawBody, err := json.Marshal(body)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The request body is not JSON serializable.")
	}

	target := strings.TrimRight(e.baseURL, "/") + "/" + endpoint + "?domain=" + strconv.Itoa(domain)
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     target,
		RawBody: string(rawBody),
		Headers: map[string]string{
			"authorization": "BasicAuth " + secret,
			"browser":       "Cli",
			"content-type":  "application/json",
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	text := strings.TrimSpace(string(raw))
	payload, decodeErr := sorftimeDecode(text)
	if status < 200 || status >= 300 {
		message := sorftimeMessage(payload)
		if message == "" {
			message = "Sorftime request failed"
		}
		return nil, providers.ProviderRedactError(sorftimeStatusError(status, message), secret)
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Sorftime returned an invalid response")
	}
	code, ok := sorftimeIntOk(record["Code"])
	if !ok {
		code, ok = sorftimeIntOk(record["code"])
	}
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Sorftime response did not include a status code")
	}
	if code != 0 {
		message := sorftimeMessage(record)
		if message == "" {
			message = "Sorftime request failed with code " + strconv.Itoa(code)
		}
		return nil, providers.ProviderRedactError(sorftimeBusinessError(code, message), secret)
	}
	out := make(map[string]any, len(record)+4)
	for key, value := range record {
		out[key] = value
	}
	for _, name := range []string{"RequestLeft", "RequestConsumed", "requestLeft", "requestConsumed", "requestleft", "requestconsumed"} {
		if value, exists := record[name]; exists {
			canonical := "RequestLeft"
			if strings.Contains(strings.ToLower(name), "consumed") {
				canonical = "RequestConsumed"
			}
			if _, ok := out[canonical]; !ok {
				out[canonical] = value
			}
		}
	}
	out["Code"] = 0
	if message := sorftimeMessage(record); message != "" {
		out["Message"] = message
	} else {
		out["Message"] = nil
	}
	if value, exists := record["Data"]; exists {
		out["Data"] = value
	} else {
		out["Data"] = record["data"]
	}
	return out, nil
}

func sorftimeNormalize(input map[string]any) map[string]any {
	var normalize func(value any, key string) any
	normalize = func(value any, key string) any {
		switch typed := value.(type) {
		case string:
			trimmed := strings.TrimSpace(typed)
			if strings.ToLower(key) == "asin" {
				return strings.ToUpper(trimmed)
			}
			return trimmed
		case []any:
			out := make([]any, 0, len(typed))
			for _, item := range typed {
				out = append(out, normalize(item, ""))
			}
			return out
		case map[string]any:
			out := make(map[string]any, len(typed))
			for name, item := range typed {
				out[name] = normalize(item, name)
			}
			return out
		default:
			return value
		}
	}
	if input == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(input))
	for key, value := range input {
		out[key] = normalize(value, key)
	}
	return out
}

func sorftimeValidate(action string, input map[string]any) error {
	requirePaired := func(start, end string) error {
		if (input[start] != nil && input[start] != "") != (input[end] != nil && input[end] != "") {
			return contract.Errorf(contract.ErrInvalidInput, "%s and %s must be provided together", start, end)
		}
		return nil
	}
	requireStartWhenEnd := func(start, end string) error {
		if input[end] != nil && input[end] != "" && (input[start] == nil || input[start] == "") {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required when %s is provided", start, end)
		}
		return nil
	}
	requireOrdered := func(start, end string) error {
		a, aok := input[start].(string)
		b, bok := input[end].(string)
		if aok && bok && a > b {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be later than %s", start, end)
		}
		return nil
	}
	switch action {
	case "get_product_details":
		if err := requireStartWhenEnd("query_trend_start_date", "query_trend_end_date"); err != nil {
			return err
		}
		if trend, _ := sorftimeIntOk(input["trend"]); trend == 2 && (input["query_trend_start_date"] != nil || input["query_trend_end_date"] != nil) {
			return contract.Errorf(contract.ErrInvalidInput, "trend must be 1 when a trend date range is provided")
		}
	case "get_category_best_sellers":
		if err := requirePaired("query_start", "query_date"); err != nil {
			return err
		}
		if input["query_start"] != nil && input["query_date"] != nil {
			domain := sorftimeInt(input, "domain", 1)
			if domain == 5 || domain == 12 || domain == 14 {
				return contract.Errorf(contract.ErrInvalidInput, "historical category lookup is not supported for domains 5, 12, or 14")
			}
		}
	case "list_credit_usage":
		if err := requirePaired("query_start_date", "query_end_date"); err != nil {
			return err
		}
		return requireOrdered("query_start_date", "query_end_date")
	case "search_products":
		domain := sorftimeInt(input, "domain", 1)
		if input["query_month"] != nil && (domain == 5 || domain == 12 || domain == 13) {
			return contract.Errorf(contract.ErrInvalidInput, "historical product search is not supported for domains 5, 12, or 13")
		}
		for _, pair := range [][2]string{
			{"price_min", "price_max"}, {"monthly_sales_min", "monthly_sales_max"},
			{"rating_min", "rating_max"}, {"reviews_min", "reviews_max"},
			{"subcategory_rank_min", "subcategory_rank_max"}, {"variation_count_min", "variation_count_max"},
			{"category_rank_min", "category_rank_max"},
		} {
			min, minOK := sorftimeFloatOk(input[pair[0]])
			max, maxOK := sorftimeFloatOk(input[pair[1]])
			if minOK && maxOK && min > max {
				return contract.Errorf(contract.ErrInvalidInput, "%s must not be greater than %s", pair[0], pair[1])
			}
		}
		return requireOrdered("listed_from", "listed_to")
	case "get_asin_sales_history":
		if err := requireStartWhenEnd("query_start_date", "query_end_date"); err != nil {
			return err
		}
		return requireOrdered("query_start_date", "query_end_date")
	case "get_walmart_product_sales_history":
		if err := requireStartWhenEnd("query_start_date", "query_end_date"); err != nil {
			return err
		}
		if err := requireOrdered("query_start_date", "query_end_date"); err != nil {
			return err
		}
		if start, ok := input["query_start_date"].(string); ok && start < "2023-09-01" {
			return contract.Errorf(contract.ErrInvalidInput, "query_start_date must not be earlier than 2023-09-01")
		}
	case "get_keyword_search_result_trend", "get_asin_keyword_rankings":
		if err := requireStartWhenEnd("query_start", "query_end"); err != nil {
			return err
		}
		return requireOrdered("query_start", "query_end")
	case "get_keyword_product_rankings":
		domain := sorftimeInt(input, "domain", 1)
		if domain == 1 && input["month"] == nil {
			return contract.Errorf(contract.ErrInvalidInput, "month is required for the US marketplace")
		}
		if domain != 1 && input["month"] != nil {
			return contract.Errorf(contract.ErrInvalidInput, "month is only supported for the US marketplace")
		}
	}
	return nil
}

func sorftimeBuildBody(action string, input map[string]any) map[string]any {
	body := map[string]any{}
	for inputKey, bodyKey := range sorftimeBodyFields[action] {
		if value, ok := input[inputKey]; ok && value != nil {
			body[bodyKey] = value
		}
	}
	switch action {
	case "list_credit_usage":
		switch input["platform"] {
		case "amazon":
			body["Platform"] = 0
		case "shopee":
			body["Platform"] = 1
		case "walmart":
			body["Platform"] = 2
		}
		start, sok := input["query_start_date"].(string)
		end, eok := input["query_end_date"].(string)
		if sok && eok && start != "" && end != "" {
			body["QueryDate"] = []string{start, end}
		}
	case "search_products":
		if items, ok := input["peak_selling_months"].([]any); ok {
			body["PeakSellingSeason"] = sorftimeJoin(items)
		}
	case "list_product_reviews":
		if items, ok := input["stars"].([]any); ok {
			body["Star"] = sorftimeJoin(items)
		}
		if flag, ok := input["verified_purchase_only"].(bool); ok {
			if flag {
				body["OnlyPurchase"] = 1
			} else {
				body["OnlyPurchase"] = 0
			}
		}
	case "get_keyword_search_results":
		switch input["position_type"] {
		case "all":
			body["PositionType"] = 0
		case "organic":
			body["PositionType"] = 1
		case "ad":
			body["PositionType"] = 2
		}
	case "search_keywords":
		pattern := map[string]any{}
		for inputKey, bodyKey := range map[string]string{
			"keyword": "Keyword", "rank_condition": "RankCondition",
			"search_volume_condition":      "SearchVolumeCondition",
			"weekly_rank_change_condition": "RankChangeOfWeeklyCondition", "history": "History",
		} {
			if value, ok := input[inputKey]; ok && value != nil {
				pattern[bodyKey] = value
			}
		}
		if items, ok := input["node_ids"].([]any); ok {
			pattern["NodeIdRange"] = sorftimeJoin(items)
		}
		body["Pattern"] = pattern
		if _, ok := input["page_index"]; ok {
			body["PageIndex"] = input["page_index"]
		}
		if _, ok := input["page_size"]; ok {
			body["PageSize"] = input["page_size"]
		}
	case "search_walmart_keywords":
		pattern := map[string]any{}
		for inputKey, bodyKey := range map[string]string{
			"keyword": "keyword", "rank_condition": "rankCondition", "search_volume_condition": "searchVolumeCondition",
		} {
			if value, ok := input[inputKey]; ok && value != nil {
				pattern[bodyKey] = value
			}
		}
		body["pattern"] = pattern
		if _, ok := input["page_index"]; ok {
			body["pageIndex"] = input["page_index"]
		}
		if _, ok := input["page_size"]; ok {
			body["pageSize"] = input["page_size"]
		}
	}
	return body
}

func sorftimeJoin(items []any) string {
	parts := make([]string, 0, len(items))
	for _, item := range items {
		parts = append(parts, providers.ProviderStringValue(item))
	}
	return strings.Join(parts, ",")
}

func sorftimeInt(input map[string]any, name string, fallback int) int {
	if value, ok := sorftimeIntOk(input[name]); ok {
		return value
	}
	return fallback
}

func sorftimeIntOk(value any) (int, bool) {
	number, ok := sorftimeFloatOk(value)
	return int(number), ok
}

func sorftimeFloatOk(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case int:
		return float64(typed), true
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(typed))
		return float64(parsed), err == nil
	default:
		return 0, false
	}
}

func sorftimeDecode(text string) (any, error) {
	if text == "" {
		return nil, nil
	}
	var direct any
	if err := json.Unmarshal([]byte(text), &direct); err == nil {
		if _, isString := direct.(string); !isString {
			return direct, nil
		}
	}
	encoded := text
	if value, ok := direct.(string); ok {
		encoded = value
	}
	compressed, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		if direct != nil {
			return direct, nil
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "Sorftime returned an invalid payload")
	}
	for _, decompress := range []func(io.Reader) (io.ReadCloser, error){
		func(r io.Reader) (io.ReadCloser, error) { return gzip.NewReader(r) },
		zlib.NewReader,
		func(r io.Reader) (io.ReadCloser, error) { return flate.NewReader(r), nil },
	} {
		reader, err := decompress(bytes.NewReader(compressed))
		if err != nil {
			continue
		}
		decoded, readErr := io.ReadAll(io.LimitReader(reader, 16*1024*1024))
		reader.Close()
		if readErr != nil {
			continue
		}
		var value any
		if err := json.Unmarshal(decoded, &value); err == nil {
			return value, nil
		}
	}
	if direct != nil {
		return direct, nil
	}
	return nil, contract.Errorf(contract.ErrProviderRequest, "Sorftime returned an invalid payload")
}

func sorftimeMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"Message", "message"} {
		if value, ok := record[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func sorftimeStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}

func sorftimeBusinessError(code int, message string) error {
	switch {
	case code >= 500 && code <= 502, code == 429:
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	case code == 10 || code == 11 || code == 12 || code == 13 || code == 14 || code == 15 ||
		code == 16 || code == 17 || code == 18 || code == 19 || code == 22 || code == 23 || code == 24 || code == 97:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	case code == 4 || code == 694:
		return &contract.RuntimeError{Code: "provider_error", Status: http.StatusPaymentRequired, Message: message}
	case code == 20 || code == 21 || code == 98 || code == 99:
		return &contract.RuntimeError{Code: "provider_error", Status: http.StatusConflict, Message: message}
	case code == 400 || code == 401 || code == 402:
		return &contract.RuntimeError{Code: "provider_error", Status: http.StatusForbidden, Message: message}
	default:
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
}
