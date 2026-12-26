package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const mktindexAPIBaseURL = "https://market.moojing.com/api"

type mktindexExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMktindexExecutor() *mktindexExecutor {
	return &mktindexExecutor{client: http.DefaultClient, baseURL: mktindexAPIBaseURL}
}

func (e *mktindexExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Moojing Market Intelligence", providers.APIKeyHeader("MOOJING-APIKEY", ""))
	if err != nil {
		return nil, err
	}

	path, query, err := mktindexBuildRequest(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	requestURL := e.baseURL + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     requestURL,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "Accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	envelope, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Moojing returned an invalid response."), secret)
	}
	mktStatus := providers.ProviderOptionalString(envelope, "status")
	if status < 200 || status >= 300 || mktStatus == "error" {
		message := mktindexErrorMessage(envelope)
		code, _, _ := providers.ProviderOptionalInt(envelope, "code")
		if code == -413 {
			return nil, providers.ProviderRedactError(contract.Errorf(&contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests}, "%s", message), secret)
		}
		if status < 200 || status >= 300 {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
		}
		if message == "" {
			message = "Moojing request failed"
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "%s", message), secret)
	}
	if mktStatus != "ok" {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Moojing returned an unknown response status."), secret)
	}
	if req.ActionID == "mktindex.get_shop_details" {
		return map[string]any{
			"shops":  envelope["result"],
			"errors": envelope["errors"],
		}, nil
	}
	return map[string]any{"result": envelope["result"]}, nil
}

func mktindexBuildRequest(action string, input map[string]any) (string, url.Values, error) {
	q := url.Values{}
	pathValue := func(key string) (string, error) {
		value := providers.ProviderOptionalString(input, key)
		if value == "" {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
		}
		return value, nil
	}
	addString := func(param, key string, required bool) error {
		value := providers.ProviderOptionalString(input, key)
		if value == "" && required {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
		}
		if value != "" {
			q.Set(param, value)
		}
		return nil
	}
	addInt := func(param, key string, fallback int) error {
		value, exists := input[key]
		if !exists || value == nil {
			if fallback > 0 {
				q.Set(param, strconv.Itoa(fallback))
			}
			return nil
		}
		n, ok, err := providers.ProviderOptionalInt(input, key)
		if err != nil {
			return err
		}
		if ok {
			q.Set(param, strconv.Itoa(n))
		}
		return nil
	}
	addCurrency := func() { _ = addString("currency", "currency", false) }
	paginatedMonth := func() error {
		if err := addString("start", "month", true); err != nil {
			return err
		}
		if err := addInt("page", "page", 1); err != nil {
			return err
		}
		return addInt("page_size", "pageSize", 10)
	}
	market := func(suffix string, extra func() error) (string, url.Values, error) {
		platform, err := pathValue("platform")
		if err != nil {
			return "", nil, err
		}
		categoryID, err := pathValue("categoryId")
		if err != nil {
			return "", nil, err
		}
		brandID, err := pathValue("brandId")
		if err != nil {
			return "", nil, err
		}
		path := "/platform/" + providers.JSEncode(platform) + "/cats/" +
			providers.JSEncode(categoryID) + "/brands/" + providers.JSEncode(brandID) + suffix
		if extra != nil {
			if err := extra(); err != nil {
				return "", nil, err
			}
		}
		addCurrency()
		return path, q, nil
	}
	region := func(suffix string, extra func() error) (string, url.Values, error) {
		platform, err := pathValue("platform")
		if err != nil {
			return "", nil, err
		}
		province, err := pathValue("province")
		if err != nil {
			return "", nil, err
		}
		city, err := pathValue("city")
		if err != nil {
			return "", nil, err
		}
		categoryID, err := pathValue("categoryId")
		if err != nil {
			return "", nil, err
		}
		brandID, err := pathValue("brandId")
		if err != nil {
			return "", nil, err
		}
		path := "/platform/" + providers.JSEncode(platform) + "/province/" +
			providers.JSEncode(province) + "/city/" + providers.JSEncode(city) + "/cats/" +
			providers.JSEncode(categoryID) + "/brands/" + providers.JSEncode(brandID) + suffix
		if extra != nil {
			if err := extra(); err != nil {
				return "", nil, err
			}
		}
		addCurrency()
		return path, q, nil
	}

	switch action {
	case "mktindex.list_categories":
		if err := addString("plat", "platform", true); err != nil {
			return "", nil, err
		}
		_ = addString("rcid", "rootCategoryId", false)
		_ = addString("lang", "language", false)
		_ = addString("last_time", "lastUpdatedAt", false)
		return "/cats_tree", q, nil
	case "mktindex.get_data_range":
		if err := addString("plat", "platform", true); err != nil {
			return "", nil, err
		}
		_ = addString("cid", "categoryId", false)
		_ = addString("bid", "brandId", false)
		return "/latesttime", q, nil
	case "mktindex.list_subscriptions":
		if input["mode"] == "subscribed" {
			q.Set("isdashboard", "true")
		} else {
			q.Set("isdashboard", "false")
		}
		_ = addString("lang", "language", false)
		return "/marked", q, nil
	case "mktindex.get_jd_data_versions":
		platform := providers.ProviderOptionalString(input, "platform")
		if platform == "" {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "platform is required.")
		}
		return "/platform/" + providers.JSEncode(platform) + "/version", q, nil
	case "mktindex.search_brands":
		text := providers.ProviderOptionalString(input, "query")
		if text == "" {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "query is required.")
		}
		addCurrency()
		return "/search/" + providers.JSEncode(text), q, nil
	case "mktindex.list_brand_categories":
		platform := providers.ProviderOptionalString(input, "platform")
		brandID := providers.ProviderOptionalString(input, "brandId")
		if platform == "" || brandID == "" {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "platform and brandId are required.")
		}
		addCurrency()
		return "/brandcat/platform/" + providers.JSEncode(platform) + "/brand/" + providers.JSEncode(brandID) + "/cats", q, nil
	case "mktindex.get_market_summary":
		return market("/summary", func() error {
			if err := addString("start", "month", true); err != nil {
				return err
			}
			return addString("lang", "language", true)
		})
	case "mktindex.get_market_trend":
		return market("/trend", func() error {
			if err := addString("type", "period", true); err != nil {
				return err
			}
			if include, ok := input["includeYearOverYear"].(bool); ok && include {
				q.Set("YoY", "true")
			}
			return nil
		})
	case "mktindex.list_market_breakdown":
		dimension := providers.ProviderOptionalString(input, "dimension")
		upstream := map[string]string{"category": "cat", "brand": "brand", "province": "provice"}[dimension]
		if upstream == "" {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "unsupported dimension: %s", dimension)
		}
		return market("/list", func() error {
			q.Set("type", upstream)
			if err := addString("start", "month", true); err != nil {
				return err
			}
			if err := addInt("page", "page", 1); err != nil {
				return err
			}
			return addInt("page_size", "pageSize", 10)
		})
	case "mktindex.list_hot_shops":
		return market("/hot_shops", paginatedMonth)
	case "mktindex.list_hot_items":
		return market("/hot_items", paginatedMonth)
	case "mktindex.compare_market_periods":
		return market("/compare", func() error {
			ranges, err := mktindexRanges(input["ranges"])
			if err != nil {
				return err
			}
			q.Set("compare_range", ranges)
			return nil
		})
	case "mktindex.get_comment_trend":
		return market("/comment_trend", func() error {
			return addString("type", "period", true)
		})
	case "mktindex.get_price_distribution":
		return market("/price_range", func() error {
			if err := addString("start", "month", true); err != nil {
				return err
			}
			if breakpoints, ok := input["priceBreakpoints"].([]any); ok {
				parts := make([]string, 0, len(breakpoints))
				for _, value := range breakpoints {
					parts = append(parts, providers.ProviderStringValue(value))
				}
				q.Set("pricelist", strings.Join(parts, ","))
			}
			for _, pair := range [][2]string{{"interval_size", "intervalSize"}, {"min_price", "minPrice"}, {"max_price", "maxPrice"}, {"range_length", "rangeCount"}} {
				if n, ok, err := providers.ProviderOptionalNumber(input, pair[1]); err != nil {
					return err
				} else if ok {
					q.Set(pair[0], strconv.FormatFloat(n, 'f', -1, 64))
				}
			}
			return nil
		})
	case "mktindex.list_spus":
		return market("/spu", func() error { return addString("start", "month", true) })
	case "mktindex.get_region_market_summary":
		return region("/summary", func() error {
			if err := addString("start", "month", true); err != nil {
				return err
			}
			return addString("lang", "language", true)
		})
	case "mktindex.get_region_market_trend":
		return region("/trend", func() error { return addString("type", "period", true) })
	case "mktindex.list_region_market_breakdown":
		dimension := providers.ProviderOptionalString(input, "dimension")
		upstream := map[string]string{"category": "cat", "brand": "brand", "city": "city"}[dimension]
		if upstream == "" {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "unsupported region dimension: %s", dimension)
		}
		return region("/list", func() error {
			q.Set("type", upstream)
			return paginatedMonth()
		})
	case "mktindex.list_region_hot_shops":
		return region("/hot_shops", paginatedMonth)
	case "mktindex.list_region_hot_items":
		return region("/hot_items", paginatedMonth)
	case "mktindex.compare_region_market_periods":
		return region("/compare", func() error {
			ranges, err := mktindexRanges(input["ranges"])
			if err != nil {
				return err
			}
			q.Set("compare_range", ranges)
			return nil
		})
	case "mktindex.get_platform_sales_trends":
		if err := addString("type", "period", true); err != nil {
			return "", nil, err
		}
		if err := addString("start", "startMonth", true); err != nil {
			return "", nil, err
		}
		addCurrency()
		return "/summary", q, nil
	case "mktindex.get_spu":
		platform := providers.ProviderOptionalString(input, "platform")
		spuID := providers.ProviderOptionalString(input, "spuId")
		if platform == "" || spuID == "" {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "platform and spuId are required.")
		}
		if err := addString("start", "month", true); err != nil {
			return "", nil, err
		}
		addCurrency()
		return "/platform/" + providers.JSEncode(platform) + "/spu/" + providers.JSEncode(spuID), q, nil
	case "mktindex.list_category_attributes":
		platform := providers.ProviderOptionalString(input, "platform")
		categoryID := providers.ProviderOptionalString(input, "categoryId")
		if platform == "" || categoryID == "" {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "platform and categoryId are required.")
		}
		if err := addString("start", "month", true); err != nil {
			return "", nil, err
		}
		return "/platform/" + providers.JSEncode(platform) + "/cats/" + providers.JSEncode(categoryID) + "/attrtable", q, nil
	case "mktindex.list_attribute_performance":
		if input["mode"] == "single_attribute" && providers.ProviderOptionalString(input, "attributeName") == "" {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "attributeName is required when mode is single_attribute.")
		}
		platform := providers.ProviderOptionalString(input, "platform")
		categoryID := providers.ProviderOptionalString(input, "categoryId")
		if platform == "" || categoryID == "" {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "platform and categoryId are required.")
		}
		if err := addString("start", "month", true); err != nil {
			return "", nil, err
		}
		if input["mode"] == "single_attribute" {
			q.Set("type", "single")
		} else {
			q.Set("type", "couple")
		}
		_ = addString("attr_name", "attributeName", false)
		addCurrency()
		return "/platform/" + providers.JSEncode(platform) + "/cats/" + providers.JSEncode(categoryID) + "/attr_top", q, nil
	case "mktindex.get_attribute_summary":
		attributes, ok := input["attributes"].(map[string]any)
		if !ok || len(attributes) < 1 || len(attributes) > 2 {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "attributes must contain one or two selections.")
		}
		platform := providers.ProviderOptionalString(input, "platform")
		categoryID := providers.ProviderOptionalString(input, "categoryId")
		if platform == "" || categoryID == "" {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "platform and categoryId are required.")
		}
		if err := addString("brandid", "brandId", true); err != nil {
			return "", nil, err
		}
		encoded, err := json.Marshal(attributes)
		if err != nil {
			return "", nil, err
		}
		q.Set("attrs", string(encoded))
		if err := addString("start", "month", true); err != nil {
			return "", nil, err
		}
		addCurrency()
		return "/platform/" + providers.JSEncode(platform) + "/cats/" + providers.JSEncode(categoryID) + "/attr_summary", q, nil
	case "mktindex.get_shop_sales_trend":
		for _, pair := range [][2]string{{"plat", "platform"}, {"uid", "shopId"}, {"cat_id", "categoryId"}, {"brand_id", "brandId"}, {"start", "startMonth"}} {
			if err := addString(pair[0], pair[1], true); err != nil {
				return "", nil, err
			}
		}
		addCurrency()
		return "/shop/sale/trend", q, nil
	case "mktindex.get_item_sales_trend":
		for _, pair := range [][2]string{{"plat", "platform"}, {"item_id", "itemId"}, {"start", "startMonth"}} {
			if err := addString(pair[0], pair[1], true); err != nil {
				return "", nil, err
			}
		}
		addCurrency()
		return "/item/sale/trend", q, nil
	case "mktindex.get_shop_details":
		for _, pair := range [][2]string{{"plat", "platform"}, {"start", "startMonth"}} {
			if err := addString(pair[0], pair[1], true); err != nil {
				return "", nil, err
			}
		}
		_ = addString("end", "endMonth", false)
		for _, pair := range [][2]string{{"shopname", "shopNames"}, {"id", "shopIds"}} {
			if values := mktindexStringList(input[pair[1]]); len(values) > 0 {
				q.Set(pair[0], strings.Join(values, ","))
			}
		}
		addCurrency()
		return "/shopdetail", q, nil
	default:
		return "", nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func mktindexRanges(value any) (string, error) {
	list, ok := value.([]any)
	if !ok || len(list) == 0 {
		return "", contract.Errorf(contract.ErrInvalidInput, "ranges must be a non-empty array.")
	}
	parts := make([]string, 0, len(list))
	for _, item := range list {
		record, ok := item.(map[string]any)
		if !ok {
			return "", contract.Errorf(contract.ErrInvalidInput, "ranges must contain objects.")
		}
		start := providers.ProviderOptionalString(record, "start")
		end := providers.ProviderOptionalString(record, "end")
		if start == "" || end == "" {
			return "", contract.Errorf(contract.ErrInvalidInput, "each range requires start and end.")
		}
		parts = append(parts, start+":"+end)
	}
	return strings.Join(parts, ","), nil
}

func mktindexStringList(value any) []string {
	list, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		if text := providers.ProviderStringValue(item); text != "" {
			out = append(out, text)
		}
	}
	return out
}

func mktindexErrorMessage(record map[string]any) string {
	for _, key := range []string{"message", "msg", "error"} {
		if message := providers.ProviderOptionalString(record, key); message != "" {
			return message
		}
	}
	return ""
}
