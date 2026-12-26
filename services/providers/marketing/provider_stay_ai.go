package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const stayAIAPIBaseURL = "https://api.retextion.com/api/v2"

type stayAIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewStayAIExecutor() *stayAIExecutor {
	return &stayAIExecutor{client: http.DefaultClient, baseURL: stayAIAPIBaseURL}
}

func (e *stayAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ProviderAPIKey(req.Credentials, "Stay AI", true)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path, key, queryFields := "", "", []string{}
	switch req.ActionID {
	case "stay_ai.get_account_settings":
		path, key = "/settings", "settings"
		queryFields = []string{"accountId"}
	case "stay_ai.list_subscriptions":
		path, key = "/subscriptions", "subscriptions"
		queryFields = []string{
			"email", "status", "createdAtMin", "createdAtMax", "updatedAtMin", "updatedAtMax",
			"nextBillingDateMin", "nextBillingDateMax", "prepaidNextDeliveryDateMin",
			"prepaidNextDeliveryDateMax", "page", "pageSize", "sortBy", "sortDirection",
		}
	case "stay_ai.get_subscription":
		id, err := providers.ProviderInputString(input, "subscriptionId")
		if err != nil {
			return nil, err
		}
		path, key = "/subscriptions/"+url.PathEscape(id), "subscription"
	case "stay_ai.list_orders":
		path, key = "/orders", "orders"
		queryFields = []string{"createdAtMin", "createdAtMax", "updatedAtMin", "updatedAtMax", "page", "pageSize", "sortBy", "sortDirection"}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	endpoint := e.baseURL + path
	query := url.Values{}
	for _, field := range queryFields {
		if value := providers.ProviderStringValue(input[field]); value != "" {
			query.Add(field, value)
		}
	}
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: endpoint,
		Headers: map[string]string{"x-retextion-access-token": apiKey, "accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "title")
		if message == "" {
			message = "Stay AI request failed with " + strconv.Itoa(status) + "."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	record, err := providers.ProviderJSONObject(raw, "Stay AI response")
	if err != nil {
		return nil, err
	}
	if key == "settings" || key == "subscription" {
		return map[string]any{key: record}, nil
	}
	items, ok := record["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Stay AI %s list is invalid.", key)
	}
	total, ok := providers.ProviderInteger(record["total"])
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Stay AI %s total is invalid.", key)
	}
	return map[string]any{"total": total, key: items}, nil
}
