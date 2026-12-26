package finance

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const subvisoryAPIBaseURL = "https://www.subvisory.com"

type subvisoryExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSubvisoryExecutor() *subvisoryExecutor {
	return &subvisoryExecutor{client: http.DefaultClient, baseURL: subvisoryAPIBaseURL}
}

var subvisoryFieldSets = map[string][]string{
	"subscription": {
		"name", "cost", "currency", "billingCycle", "customCycleDays", "startDate",
		"status", "categoryId", "paymentMethodId", "notes", "cancellationReason",
		"logoUrl", "url", "autoRenew",
	},
	"category":      {"name", "color", "icon", "isDefault", "sortOrder"},
	"paymentMethod": {"label", "type", "icon", "sortOrder"},
}

type subvisoryRoute struct {
	method string
	path   string
	fields string
	id     bool
}

var subvisoryRoutes = map[string]subvisoryRoute{
	"subvisory.list_subscriptions":    {method: http.MethodGet, path: "/api/v1/subscriptions"},
	"subvisory.create_subscription":   {method: http.MethodPost, path: "/api/v1/subscriptions", fields: "subscription"},
	"subvisory.get_subscription":      {method: http.MethodGet, path: "/api/v1/subscriptions/%s", id: true},
	"subvisory.update_subscription":   {method: http.MethodPut, path: "/api/v1/subscriptions/%s", fields: "subscription", id: true},
	"subvisory.delete_subscription":   {method: http.MethodDelete, path: "/api/v1/subscriptions/%s", id: true},
	"subvisory.list_categories":       {method: http.MethodGet, path: "/api/v1/categories"},
	"subvisory.create_category":       {method: http.MethodPost, path: "/api/v1/categories", fields: "category"},
	"subvisory.get_category":          {method: http.MethodGet, path: "/api/v1/categories/%s", id: true},
	"subvisory.update_category":       {method: http.MethodPut, path: "/api/v1/categories/%s", fields: "category", id: true},
	"subvisory.delete_category":       {method: http.MethodDelete, path: "/api/v1/categories/%s", id: true},
	"subvisory.list_payment_methods":  {method: http.MethodGet, path: "/api/v1/payment-methods"},
	"subvisory.create_payment_method": {method: http.MethodPost, path: "/api/v1/payment-methods", fields: "paymentMethod"},
	"subvisory.get_payment_method":    {method: http.MethodGet, path: "/api/v1/payment-methods/%s", id: true},
	"subvisory.update_payment_method": {method: http.MethodPut, path: "/api/v1/payment-methods/%s", fields: "paymentMethod", id: true},
	"subvisory.delete_payment_method": {method: http.MethodDelete, path: "/api/v1/payment-methods/%s", id: true},
}

func (e *subvisoryExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Subvisory", providers.APIKeyHeader("X-API-Key", ""))
	if err != nil {
		return nil, err
	}
	route, ok := subvisoryRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.path
	if route.id {
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		path = strings.Replace(path, "%s", providers.JSEncode(id), 1)
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"}
	var body any
	if route.fields != "" {
		keys := subvisoryFieldSets[route.fields]
		payload := make(map[string]any, len(keys))
		for _, key := range keys {
			if value, present := input[key]; present {
				payload[key] = value
			}
		}
		if len(payload) > 0 {
			body = payload
			headers["content-type"] = "application/json"
		}
	}
	raw, _, err := providers.ProviderRESTCall(ctx, e.client, providers.ProviderCall{
		Method: route.method, URL: e.baseURL + path, Headers: headers, Body: body,
	}, "Subvisory", secret, false)
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONObjectExact(raw, "Subvisory response")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return payload, nil
}
