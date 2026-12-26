package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const skioAPIBaseURL = "https://api.skio.com/public-rest-api-http"

type skioExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSkioExecutor() *skioExecutor {
	return &skioExecutor{client: http.DefaultClient, baseURL: skioAPIBaseURL}
}

var skioQueryFields = map[string][]string{
	"skio.list_orders":           {"first", "after", "id", "platformId", "createdAfter", "createdBefore", "updatedAfter", "updatedBefore", "storefrontUserId"},
	"skio.list_products":         {"first", "after", "id", "platformId", "ids", "platformIds", "status", "tags", "updatedAfter", "updatedBefore"},
	"skio.list_storefront_users": {"first", "after", "id", "platformId", "createdAfter", "createdBefore", "updatedAfter", "updatedBefore", "email"},
	"skio.list_subscriptions":    {"first", "after", "id", "platformId", "createdAfter", "createdBefore", "updatedAfter", "updatedBefore", "storefrontUserId", "status", "nextBillingDateAfter", "nextBillingDateBefore"},
}

var skioPaths = map[string]string{
	"skio.list_orders":           "/orders",
	"skio.list_products":         "/products",
	"skio.list_storefront_users": "/storefront-users",
	"skio.list_subscriptions":    "/subscriptions",
}

func (e *skioExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	queryFields, ok := skioQueryFields[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	query := url.Values{}
	for _, key := range queryFields {
		if value, ok := input[key]; ok && value != nil && value != "" {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + skioPaths[req.ActionID]
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "Skio")
	if err != nil {
		return nil, err
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: target,
		Headers: map[string]string{
			"accept":        "application/json",
			"Authorization": "API " + secret,
			"user-agent":    providers.ProviderUserAgent,
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status >= 400 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Skio")
	}
	payload, err := providers.ProviderJSONObject(raw, "Skio")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	data, ok := payload["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Skio response data is invalid.")
	}
	pageInfo, ok := payload["pageInfo"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Skio response pageInfo is invalid.")
	}
	hasNext, ok := pageInfo["hasNextPage"].(bool)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Skio response pageInfo.hasNextPage is invalid.")
	}
	cursor := func(key string) (any, error) {
		value := pageInfo[key]
		if value == nil {
			return nil, nil
		}
		text, ok := value.(string)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Skio response pageInfo.%s is invalid.", key)
		}
		return text, nil
	}
	startCursor, err := cursor("startCursor")
	if err != nil {
		return nil, err
	}
	endCursor, err := cursor("endCursor")
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"data": data,
		"pageInfo": map[string]any{
			"hasNextPage": hasNext,
			"startCursor": startCursor,
			"endCursor":   endCursor,
		},
	}, nil
}
