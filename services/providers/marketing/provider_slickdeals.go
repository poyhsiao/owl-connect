package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const slickdealsAPIBaseURL = "https://api-syn.slickdeals.net/sdapi/syndication/1"

type slickdealsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSlickdealsExecutor() *slickdealsExecutor {
	return &slickdealsExecutor{client: http.DefaultClient, baseURL: slickdealsAPIBaseURL}
}

var slickdealsQueryFields = map[string][]string{
	"slickdeals.list_articles": {"sortBy", "storeId", "sortOrder", "expired", "page", "perPage", "utmCampaign"},
	"slickdeals.list_coupons":  {"categoryId", "storeId", "type", "monetizedOnly", "sortBy", "country", "sitewide", "sortOrder", "expired", "page", "perPage", "utmCampaign"},
	"slickdeals.list_deals":    {"includeStoreIds[]", "includeCategoryIds[]", "includeBrandIds[]", "type", "createdAfter", "sortOrder", "expired", "page", "perPage", "utmCampaign"},
	"slickdeals.list_stores":   {"storeName", "monetizedOnly", "country", "page", "perPage"},
}

var slickdealsPaths = map[string]string{
	"slickdeals.list_articles":   "/articles",
	"slickdeals.list_brands":     "/brands",
	"slickdeals.list_categories": "/categories",
	"slickdeals.list_coupons":    "/coupons",
	"slickdeals.list_deals":      "/deals",
	"slickdeals.list_stores":     "/stores",
	"slickdeals.list_types":      "/types",
}

func (e *slickdealsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, ok := slickdealsPaths[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "Slickdeals")
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	if req.ActionID == "slickdeals.list_stores" && input["storeName"] != nil && input["monetizedOnly"] != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "storeName and monetizedOnly cannot be used together.")
	}
	query := url.Values{}
	for _, field := range slickdealsQueryFields[req.ActionID] {
		inputKey := strings.TrimSuffix(field, "[]")
		value, exists := input[inputKey]
		if !exists || value == nil {
			continue
		}
		if strings.HasSuffix(field, "[]") {
			items, ok := value.([]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array.", inputKey)
			}
			for _, item := range items {
				query.Add(field, providers.ProviderStringValue(item))
			}
			continue
		}
		query.Set(field, providers.ProviderStringValue(value))
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: target,
		Headers: map[string]string{
			"accept":        "application/json",
			"Authorization": "Bearer " + secret,
			"user-agent":    providers.ProviderUserAgent,
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status >= 400 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Slickdeals")
	}
	payload, err := providers.ProviderJSONObject(raw, "Slickdeals")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	out, err := slickdealsNormalize(req.ActionID, payload, input)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return out, nil
}

func slickdealsNormalize(action string, payload, input map[string]any) (any, error) {
	switch action {
	case "slickdeals.list_types":
		couponTypes, err := slickdealsStringArray(payload["couponTypes"])
		if err != nil {
			return nil, err
		}
		dealTypes, err := slickdealsStringArray(payload["dealTypes"])
		if err != nil {
			return nil, err
		}
		return map[string]any{"couponTypes": couponTypes, "dealTypes": dealTypes}, nil
	case "slickdeals.list_brands", "slickdeals.list_categories":
		key := "brands"
		fields := []string{"brands", "categories"}
		if action == "slickdeals.list_categories" {
			key, fields = "categories", []string{"categories"}
		}
		items, err := slickdealsObjectCollection(payload, fields, key)
		if err != nil {
			return nil, err
		}
		return map[string]any{key: items}, nil
	default:
		key := map[string]string{
			"slickdeals.list_articles": "articles",
			"slickdeals.list_coupons":  "coupons",
			"slickdeals.list_deals":    "deals",
			"slickdeals.list_stores":   "stores",
		}[action]
		defaultPerPage := 25
		if action == "slickdeals.list_deals" {
			defaultPerPage = 20
		}
		items, err := slickdealsObjectCollection(payload, []string{key}, key)
		if err != nil {
			return nil, err
		}
		page := slickdealsIntOrFallback(payload["page"], input["page"], 1)
		perPage := slickdealsIntOrFallback(payload["perPage"], input["perPage"], defaultPerPage)
		return map[string]any{
			key:          items,
			"pagination": map[string]any{"page": page, "perPage": perPage},
		}, nil
	}
}

func slickdealsObjectCollection(value any, fields []string, label string) ([]any, error) {
	if items, ok := value.([]any); ok {
		return slickdealsRequireObjects(items, label)
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Slickdeals %s response is not an object.", label)
	}
	for _, field := range fields {
		if items, ok := object[field].([]any); ok {
			return slickdealsRequireObjects(items, label)
		}
	}
	return nil, contract.Errorf(contract.ErrProviderRequest, "Slickdeals response is missing %s collection.", label)
}

func slickdealsRequireObjects(items []any, label string) ([]any, error) {
	for _, item := range items {
		if _, ok := item.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Slickdeals %s contains an invalid item.", label)
		}
	}
	return items, nil
}

func slickdealsStringArray(value any) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Slickdeals response field is not a string array.")
	}
	for _, item := range items {
		if _, ok := item.(string); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Slickdeals response field is not a string array.")
		}
	}
	return items, nil
}

func slickdealsIntOrFallback(primary, fallback any, defaultVal int) int {
	for _, value := range []any{primary, fallback} {
		if number, ok := value.(float64); ok && number == float64(int(number)) {
			return int(number)
		}
	}
	return defaultVal
}
