package marketing

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	echotikOrigin = "https://open.echotik.live/api/v3"
	echotikLabel  = "EchoTik"
)

type echotikExecutor struct {
	client *http.Client
	origin string
}

func NewEchoTikExecutor() *echotikExecutor {
	return &echotikExecutor{client: http.DefaultClient, origin: echotikOrigin}
}

type echotikCredential struct {
	username string
	password string
	auth     string
}

func readEchoTikCredential(credentials string) (echotikCredential, error) {
	values := map[string]string{}
	if strings.TrimSpace(credentials) != "" {
		var raw map[string]any
		if err := json.Unmarshal([]byte(credentials), &raw); err != nil {
			return echotikCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "EchoTik Connection credential must be a JSON object.")
		}
		for key, value := range raw {
			if text, ok := value.(string); ok {
				values[key] = strings.TrimSpace(text)
			}
		}
	}
	cred := echotikCredential{username: values["username"], password: values["password"]}
	if cred.username == "" || cred.password == "" {
		return echotikCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "EchoTik Connection credential needs username and password.")
	}
	cred.auth = base64.StdEncoding.EncodeToString([]byte(cred.username + ":" + cred.password))
	return cred, nil
}

func (e *echotikExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	cred, err := readEchoTikCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path, query, err := echotikRoute(req.ActionID, input)
	if err != nil {
		return nil, err
	}
	target := strings.TrimRight(e.origin, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
		Headers: map[string]string{
			"accept":        "application/json",
			"authorization": "Basic " + cred.auth,
			"user-agent":    providers.ProviderUserAgent,
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, cred.password, cred.auth)
	}
	var envelope map[string]any
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "EchoTik returned an invalid JSON response."), cred.password, cred.auth)
	}
	code := providers.ProviderStringValue(envelope["code"])
	if status < 200 || status >= 300 || (code != "" && code != "0") {
		detail := providers.ProviderJSONErrorMessage(raw, "message", "detail")
		if detail == "" {
			detail = fmt.Sprintf("%s request failed with HTTP %d", echotikLabel, status)
		}
		return nil, providers.ProviderRedactAll(providers.ProviderStatusError(status, detail), cred.password, cred.auth)
	}
	return envelope, nil
}

func echotikRoute(actionID string, input map[string]any) (string, url.Values, error) {
	query := url.Values{}
	switch strings.TrimPrefix(actionID, "echotik.") {
	case "list_product_categories":
		level, ok, err := providers.ProviderOptionalInt(input, "level")
		if err != nil || !ok || level < 1 || level > 3 {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "level must be 1, 2 or 3.")
		}
		if _, err := providers.ProviderInputString(input, "language"); err != nil {
			return "", nil, err
		}
		echotikQuery(query, input, map[string]string{"language": "language", "parentCategoryId": "parent_id"})
		return fmt.Sprintf("/echotik/category/l%d", level), query, nil
	case "resolve_product_id":
		shareURL, err := providers.ProviderInputString(input, "shareUrl")
		if err != nil {
			return "", nil, err
		}
		if !strings.HasPrefix(shareURL, "https://www.tiktok.com/") && !strings.HasPrefix(shareURL, "https://vm.tiktok.com/") {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "shareUrl must be a TikTok share URL.")
		}
		query.Set("share_url", shareURL)
		return "/realtime/extract_product_id", query, nil
	case "list_products":
		if _, err := providers.ProviderInputString(input, "region"); err != nil {
			return "", nil, err
		}
		echotikQuery(query, input, echotikProductListFields)
		return "/echotik/product/list", query, nil
	case "list_product_comments":
		if _, err := providers.ProviderInputString(input, "productId"); err != nil {
			return "", nil, err
		}
		echotikQuery(query, input, map[string]string{"productId": "product_id", "minimumRating": "min_rating", "maximumRating": "max_rating", "page": "page_num", "pageSize": "page_size"})
		return "/echotik/product/comment", query, nil
	case "get_product_details":
		ids, err := echotikIDList(input, "productIds")
		if err != nil {
			return "", nil, err
		}
		query.Set("product_ids", ids)
		return "/echotik/product/detail", query, nil
	case "get_product_trend":
		for _, field := range []string{"productId", "startDate", "endDate"} {
			if _, err := providers.ProviderInputString(input, field); err != nil {
				return "", nil, err
			}
		}
		echotikQuery(query, input, map[string]string{"productId": "product_id", "startDate": "start_date", "endDate": "end_date", "page": "page_num", "pageSize": "page_size"})
		return "/echotik/product/trend", query, nil
	case "get_category_overview":
		if _, err := providers.ProviderInputString(input, "categoryId"); err != nil {
			return "", nil, err
		}
		echotikQuery(query, input, map[string]string{"categoryId": "category_id", "region": "region"})
		return "/echotik/category/product/detail", query, nil
	case "get_category_trend":
		for _, field := range []string{"region", "startDate", "endDate"} {
			if _, err := providers.ProviderInputString(input, field); err != nil {
				return "", nil, err
			}
		}
		echotikQuery(query, input, map[string]string{"region": "region", "categoryId": "category_id", "categoryLevel2Id": "category_l2_id", "categoryLevel3Id": "category_l3_id", "startDate": "start_date", "endDate": "end_date", "page": "page_num", "pageSize": "page_size"})
		return "/echotik/category/trend", query, nil
	case "list_product_influencers":
		if _, err := providers.ProviderInputString(input, "productId"); err != nil {
			return "", nil, err
		}
		echotikQuery(query, input, map[string]string{"productId": "product_id", "page": "page_num", "pageSize": "page_size"})
		return "/echotik/product/influencer/list", query, nil
	case "list_product_videos":
		if _, err := providers.ProviderInputString(input, "productId"); err != nil {
			return "", nil, err
		}
		echotikQuery(query, input, map[string]string{"productId": "product_id", "userId": "user_id", "createdFrom": "created_from", "createdTo": "created_to", "page": "page_num", "pageSize": "page_size"})
		return "/echotik/product/video/list", query, nil
	case "list_product_lives":
		if _, err := providers.ProviderInputString(input, "productId"); err != nil {
			return "", nil, err
		}
		echotikQuery(query, input, map[string]string{"productId": "product_id", "createdFrom": "created_from", "createdTo": "created_to", "page": "page_num", "pageSize": "page_size"})
		return "/echotik/product/live/list", query, nil
	case "list_product_rankings":
		for _, field := range []string{"date", "region", "metric", "period"} {
			if _, err := providers.ProviderInputString(input, field); err != nil {
				return "", nil, err
			}
		}
		echotikQuery(query, input, map[string]string{"date": "date", "region": "region", "metric": "metric", "period": "period", "storeType": "store_type", "categoryId": "category_id", "categoryLevel2Id": "category_l2_id", "categoryLevel3Id": "category_l3_id", "page": "page_num", "pageSize": "page_size"})
		return "/echotik/product/ranklist", query, nil
	case "get_shop_details":
		if _, err := providers.ProviderInputString(input, "shopId"); err != nil {
			return "", nil, err
		}
		echotikQuery(query, input, map[string]string{"shopId": "shop_id"})
		return "/echotik/seller/detail", query, nil
	case "get_influencer_details":
		echotikQuery(query, input, map[string]string{"userIds": "user_ids", "uniqueIds": "unique_ids"})
		return "/echotik/influencer/detail", query, nil
	case "get_video_details":
		ids, err := echotikIDList(input, "videoIds")
		if err != nil {
			return "", nil, err
		}
		query.Set("video_ids", ids)
		return "/echotik/video/detail", query, nil
	case "get_live_details":
		ids, err := echotikIDList(input, "roomIds")
		if err != nil {
			return "", nil, err
		}
		query.Set("room_ids", ids)
		return "/echotik/live/detail", query, nil
	default:
		return "", nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", actionID)
	}
}

var echotikProductListFields = map[string]string{
	"region": "region", "categoryId": "category_id", "categoryLevel2Id": "category_l2_id", "categoryLevel3Id": "category_l3_id",
	"minimumTotalSales": "min_total_sale_cnt", "maximumTotalSales": "max_total_sale_cnt",
	"minimumSales30Days": "min_total_sale_30d_cnt", "maximumSales30Days": "max_total_sale_30d_cnt",
	"minimumPrice": "min_spu_avg_price", "maximumPrice": "max_spu_avg_price",
	"minimumCommissionRate": "min_product_commission_rate", "maximumCommissionRate": "max_product_commission_rate",
	"minimumInfluencerCount": "min_total_ifl_cnt", "maximumInfluencerCount": "max_total_ifl_cnt",
	"minimumVideoCount": "min_total_video_cnt", "maximumVideoCount": "max_total_video_cnt",
	"minimumRating": "min_product_rating", "maximumRating": "max_product_rating",
	"minimumTotalGmv": "min_total_sale_gmv_amt", "maximumTotalGmv": "max_total_sale_gmv_amt",
	"minimumGmv30Days": "min_total_sale_gmv_30d_amt", "maximumGmv30Days": "max_total_sale_gmv_30d_amt",
	"salesTrend": "sales_trend_flag", "salesChannel": "sales_flag", "storeType": "from_flag",
	"managedShop": "is_s_shop", "freeShipping": "free_shipping", "listedOnly": "off_mark",
	"hotProduct": "is_hot", "brandedStore": "shop_type", "sortBy": "product_sort_field", "sortOrder": "sort_type",
	"page": "page_num", "pageSize": "page_size",
}

func echotikIDList(input map[string]any, name string) (string, error) {
	value, ok := input[name]
	if !ok || value == nil {
		return "", nil
	}
	items, ok := value.([]any)
	if !ok {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be an array of strings.", name)
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s must contain non-empty strings.", name)
		}
		out = append(out, text)
	}
	return strings.Join(out, ","), nil
}

func echotikQuery(query url.Values, input map[string]any, fields map[string]string) {
	for inputKey, queryKey := range fields {
		value, ok := input[inputKey]
		if !ok || value == nil {
			continue
		}
		switch v := value.(type) {
		case string:
			if strings.TrimSpace(v) != "" {
				query.Set(queryKey, v)
			}
		case bool:
			if v {
				query.Set(queryKey, "1")
			} else {
				query.Set(queryKey, "0")
			}
		case float64:
			query.Set(queryKey, strconv.FormatFloat(v, 'f', -1, 64))
		case int:
			query.Set(queryKey, strconv.Itoa(v))
		}
	}
}
