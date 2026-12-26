package finance

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const revenuecatBaseURL = "https://api.revenuecat.com"

type revenuecatExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRevenuecatExecutor() *revenuecatExecutor {
	return &revenuecatExecutor{client: http.DefaultClient, baseURL: revenuecatBaseURL}
}

type revenuecatRoute struct {
	path     string
	list     bool
	wrapKey  string
	required []string
	query    []string
}

var revenuecatRoutes = map[string]revenuecatRoute{
	"revenuecat.list_projects":                     {path: "/v2/projects", list: true, query: []string{"starting_after", "limit"}},
	"revenuecat.list_customers":                    {path: "/v2/projects/{projectId}/customers", list: true, required: []string{"projectId"}, query: []string{"starting_after", "limit", "search"}},
	"revenuecat.get_customer":                      {path: "/v2/projects/{projectId}/customers/{customerId}", wrapKey: "customer", required: []string{"projectId", "customerId"}, query: []string{"expand"}},
	"revenuecat.list_customer_subscriptions":       {path: "/v2/projects/{projectId}/customers/{customerId}/subscriptions", list: true, required: []string{"projectId", "customerId"}, query: []string{"starting_after", "limit"}},
	"revenuecat.get_subscription":                  {path: "/v2/projects/{projectId}/subscriptions/{subscriptionId}", wrapKey: "subscription", required: []string{"projectId", "subscriptionId"}},
	"revenuecat.search_subscriptions":              {path: "/v2/projects/{projectId}/subscriptions", list: true, required: []string{"projectId", "storeSubscriptionIdentifier"}, query: []string{"store_subscription_identifier", "include_scheduled"}},
	"revenuecat.list_customer_active_entitlements": {path: "/v2/projects/{projectId}/customers/{customerId}/active_entitlements", list: true, required: []string{"projectId", "customerId"}, query: []string{"starting_after", "limit"}},
	"revenuecat.list_entitlements":                 {path: "/v2/projects/{projectId}/entitlements", list: true, required: []string{"projectId"}, query: []string{"starting_after", "limit"}},
	"revenuecat.list_offerings":                    {path: "/v2/projects/{projectId}/offerings", list: true, required: []string{"projectId"}, query: []string{"starting_after", "limit", "expand"}},
	"revenuecat.list_products":                     {path: "/v2/projects/{projectId}/products", list: true, required: []string{"projectId"}, query: []string{"starting_after", "limit"}},
	"revenuecat.get_overview_metrics":              {path: "/v2/projects/{projectId}/metrics/overview", wrapKey: "metrics", required: []string{"projectId"}, query: []string{"currency"}},
	"revenuecat.get_revenue_metric":                {path: "/v2/projects/{projectId}/metrics/revenue", wrapKey: "metric", required: []string{"projectId", "startDate", "endDate"}, query: []string{"start_date", "end_date", "currency", "revenue_type"}},
}

func (e *revenuecatExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := revenuecatRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "RevenueCat", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, key := range route.required {
		if _, err := providers.ProviderInputString(input, key); err != nil {
			return nil, err
		}
	}
	path := route.path
	for placeholder, key := range map[string]string{"projectId": "projectId", "customerId": "customerId", "subscriptionId": "subscriptionId"} {
		if value, err := providers.ProviderInputString(input, key); err == nil {
			path = revenuecatReplacePath(path, placeholder, value)
		}
	}
	query := url.Values{}
	for _, key := range route.query {
		value, exists := revenuecatQueryInput(input, key)
		if !exists {
			continue
		}
		if array, ok := value.([]any); ok {
			for _, item := range array {
				query.Add(key, providers.ProviderStringValue(item))
			}
			continue
		}
		query.Set(key, providers.ProviderQueryString(value))
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: target, Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONObject(raw, "RevenueCat")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(revenuecatStatusError(status, payload), secret)
	}
	if route.list {
		items, ok := payload["items"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "RevenueCat response is missing items.")
		}
		object, _ := payload["object"].(string)
		if object == "" {
			object = "list"
		}
		nextPage, _ := payload["next_page"].(string)
		urlValue, _ := payload["url"].(string)
		return map[string]any{"object": object, "items": items, "nextPage": nextPage, "url": urlValue}, nil
	}

	return map[string]any{route.wrapKey: payload}, nil
}

func revenuecatReplacePath(path, placeholder, value string) string {
	return strings.ReplaceAll(path, "{"+placeholder+"}", providers.JSEncode(value))
}

var revenuecatQueryAliases = map[string]string{
	"starting_after":                "startingAfter",
	"limit":                         "limit",
	"search":                        "search",
	"expand":                        "expand",
	"store_subscription_identifier": "storeSubscriptionIdentifier",
	"include_scheduled":             "includeScheduled",
	"start_date":                    "startDate",
	"end_date":                      "endDate",
	"currency":                      "currency",
	"revenue_type":                  "revenueType",
}

func revenuecatQueryInput(input map[string]any, key string) (any, bool) {
	alias := revenuecatQueryAliases[key]
	if value, ok := input[key]; ok && value != nil {
		return value, true
	}
	if value, ok := input[alias]; ok && value != nil {
		return value, true
	}

	return nil, false
}

func revenuecatStatusError(status int, payload any) error {
	message := providers.ProviderRESTPayloadMessage(payload)
	if message == "" {
		message = "RevenueCat request failed with HTTP " + strconv.Itoa(status)
	}
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status >= 400 && status < 500 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(http.StatusBadGateway, message)
}
