package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const tiktokbusinessAPIBaseURL = "https://business-api.tiktok.com/open_api"

type TikTokBusinessRoute struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var tiktokbusinessRequiredFields = map[string][]string{
	"tiktok_business.check_gmv_max_shop_ad_usage":           nil,
	"tiktok_business.get_gmv_max_bid_recommendation":        []string{"advertiserId", "storeId", "shoppingAdsType", "optimizationGoal"},
	"tiktok_business.get_gmv_max_campaign_info":             nil,
	"tiktok_business.get_gmv_max_custom_anchor_video_list":  nil,
	"tiktok_business.get_gmv_max_exclusive_authorization":   nil,
	"tiktok_business.get_gmv_max_identities":                nil,
	"tiktok_business.get_gmv_max_report":                    []string{"advertiserId", "storeIds", "dimensions", "metrics", "startDate", "endDate"},
	"tiktok_business.get_gmv_max_sessions":                  nil,
	"tiktok_business.get_gmv_max_shop_video_anchors":        []string{"advertiserId", "storeId", "storeAuthorizedBcId"},
	"tiktok_business.get_gmv_max_videos":                    []string{"advertiserId", "storeId", "storeAuthorizedBcId"},
	"tiktok_business.list_advertisers":                      nil,
	"tiktok_business.list_campaigns":                        []string{"advertiserId"},
	"tiktok_business.list_gmv_max_occupied_custom_shop_ads": nil,
	"tiktok_business.list_gmv_max_sessions":                 nil,
	"tiktok_business.list_gmv_max_stores":                   nil,
}

var tiktokbusinessRoutes = map[string]TikTokBusinessRoute{
	"tiktok_business.check_gmv_max_shop_ad_usage": {
		Method: "GET",
		Path:   "/v1.3/gmv_max/store/shop_ad_usage_check/",
		QueryMap: map[string]string{
			"advertiser_id": "advertiserId",
			"store_id":      "storeId",
		},
	},
	"tiktok_business.get_gmv_max_bid_recommendation": {
		Method: "GET",
		Path:   "/v1.3/gmv_max/bid/recommend/",
		QueryMap: map[string]string{
			"advertiser_id":     "advertiserId",
			"identity_id":       "identityId",
			"item_group_ids":    "itemGroupIds",
			"optimization_goal": "optimizationGoal",
			"shopping_ads_type": "shoppingAdsType",
			"store_id":          "storeId",
		},
	},
	"tiktok_business.get_gmv_max_campaign_info": {
		Method: "GET",
		Path:   "/v1.3/campaign/gmv_max/info/",
		QueryMap: map[string]string{
			"advertiser_id": "advertiserId",
			"campaign_id":   "campaignId",
		},
	},
	"tiktok_business.get_gmv_max_custom_anchor_video_list": {
		Method: "GET",
		Path:   "/v2.0/gmv_max/creation/custom_anchor_video_list/get/",
		QueryMap: map[string]string{
			"advertiser_id":                   "advertiserId",
			"campaign_custom_anchor_video_id": "campaignCustomAnchorVideoId",
			"custom_anchor_video_list":        "customAnchorVideoList",
		},
	},
	"tiktok_business.get_gmv_max_exclusive_authorization": {
		Method: "GET",
		Path:   "/v1.3/gmv_max/exclusive_authorization/get/",
		QueryMap: map[string]string{
			"advertiser_id":          "advertiserId",
			"store_authorized_bc_id": "storeAuthorizedBcId",
			"store_id":               "storeId",
		},
	},
	"tiktok_business.get_gmv_max_identities": {
		Method: "GET",
		Path:   "/v1.3/gmv_max/identity/get/",
		QueryMap: map[string]string{
			"advertiser_id":          "advertiserId",
			"store_authorized_bc_id": "storeAuthorizedBcId",
			"store_id":               "storeId",
		},
	},
	"tiktok_business.get_gmv_max_report": {
		Method: "GET",
		Path:   "/v1.3/gmv_max/report/get/",
		QueryMap: map[string]string{
			"advertiser_id":        "advertiserId",
			"context_info":         "contextInfo",
			"dimensions":           "dimensions",
			"enable_total_metrics": "enableTotalMetrics",
			"end_date":             "endDate",
			"filtering":            "filtering",
			"metrics":              "metrics",
			"page":                 "page",
			"page_size":            "pageSize",
			"sort_field":           "sortField",
			"sort_type":            "sortType",
			"start_date":           "startDate",
			"store_ids":            "storeIds",
		},
	},
	"tiktok_business.get_gmv_max_sessions": {
		Method: "GET",
		Path:   "/v1.3/campaign/gmv_max/session/get/",
		QueryMap: map[string]string{
			"advertiser_id": "advertiserId",
			"session_ids":   "sessionIds",
		},
	},
	"tiktok_business.get_gmv_max_shop_video_anchors": {
		Method: "GET",
		Path:   "/v2.0/gmv_max/creation/shop_video/video_anchors/",
		QueryMap: map[string]string{
			"advertiser_id":          "advertiserId",
			"page":                   "page",
			"page_size":              "pageSize",
			"store_authorized_bc_id": "storeAuthorizedBcId",
			"store_id":               "storeId",
			"video_ids":              "videoIds",
		},
	},
	"tiktok_business.get_gmv_max_videos": {
		Method: "GET",
		Path:   "/v1.3/gmv_max/video/get/",
		QueryMap: map[string]string{
			"advertiser_id":          "advertiserId",
			"custom_posts_eligible":  "customPostsEligible",
			"identity_list":          "identityList",
			"keyword":                "keyword",
			"need_auth_code_video":   "needAuthCodeVideo",
			"page":                   "page",
			"page_size":              "pageSize",
			"sort_field":             "sortField",
			"sort_type":              "sortType",
			"spu_id_list":            "spuIdList",
			"store_authorized_bc_id": "storeAuthorizedBcId",
			"store_id":               "storeId",
		},
	},
	"tiktok_business.list_advertisers": {
		Method: "GET",
		Path:   "/v1.3/oauth2/advertiser/get/",
	},
	"tiktok_business.list_campaigns": {
		Method: "GET",
		Path:   "/v1.3/campaign/get/",
		QueryMap: map[string]string{
			"advertiser_id":                   "advertiserId",
			"exclude_field_types_in_response": "excludeFieldTypesInResponse",
			"fields":                          "fields",
			"filtering":                       "filtering",
			"page":                            "page",
			"page_size":                       "pageSize",
		},
		ExtraRequired: []string{"advertiserId"},
	},
	"tiktok_business.list_gmv_max_occupied_custom_shop_ads": {
		Method: "GET",
		Path:   "/v1.3/gmv_max/occupied_custom_shop_ads/list/",
		QueryMap: map[string]string{
			"advertiser_id":       "advertiserId",
			"asset_ids":           "assetIds",
			"occupied_asset_type": "occupiedAssetType",
			"store_id":            "storeId",
		},
	},
	"tiktok_business.list_gmv_max_sessions": {
		Method: "GET",
		Path:   "/v1.3/campaign/gmv_max/session/list/",
		QueryMap: map[string]string{
			"advertiser_id": "advertiserId",
			"campaign_id":   "campaignId",
		},
	},
	"tiktok_business.list_gmv_max_stores": {
		Method: "GET",
		Path:   "/v1.3/gmv_max/store/list/",
		QueryMap: map[string]string{
			"advertiser_id": "advertiserId",
		},
	},
}

type TikTokBusinessExecutor struct {
	client   *http.Client
	baseURL  string
	tokenURL string
}

func NewTiktokBusinessExecutor() *TikTokBusinessExecutor {
	return &TikTokBusinessExecutor{client: http.DefaultClient, baseURL: tiktokbusinessAPIBaseURL, tokenURL: "https://business-api.tiktok.com/open_api/v1.3/oauth2/access_token/"}
}

func (e *TikTokBusinessExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := tiktokbusinessRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "TikTok Business")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := "https://business-api.tiktok.com/open_api/v1.3/oauth2/access_token/"
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "TikTok Business", providers.OAuth2TokenExchange{
		URL:        tokenEndpoint,
		AuthMethod: "form",
		GrantType:  "client_credentials",
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range tiktokbusinessRequiredFields[req.ActionID] {
		if err := tiktokbusinessRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := tiktokbusinessRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := tiktokbusinessPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := tiktokbusinessPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}
	if err := tiktokbusinessEncodeJSONQueries(query, input, []string{"fields", "exclude_field_types_in_response", "spu_id_list", "identity_list", "asset_ids", "custom_anchor_video_list", "video_ids", "store_ids", "dimensions", "metrics", "filtering", "context_info"}); err != nil {
		return nil, err
	}

	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "Access-Token": token}

	body, err := tiktokbusinessBuildBody(input, route)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "TikTok Business"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "TikTok Business"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "TikTok Business"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func tiktokbusinessBuildBody(input map[string]any, route TikTokBusinessRoute) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}
	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func tiktokbusinessRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func tiktokbusinessPathValue(input map[string]any, name string) (string, error) {
	if err := tiktokbusinessRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func tiktokbusinessEncodeJSONQueries(query url.Values, input map[string]any, keys []string) error {
	for _, key := range keys {
		value, ok := input[key]
		if !ok || value == nil {
			continue
		}
		switch value.(type) {
		case []any, map[string]any:
			encoded, err := json.Marshal(value)
			if err != nil {
				return contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}
	return nil
}
