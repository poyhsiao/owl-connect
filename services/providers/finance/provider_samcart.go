package finance

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const samcartAPIBaseURL = "https://api.samcart.com/v1"

type samcartExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSamcartExecutor() *samcartExecutor {
	return &samcartExecutor{client: http.DefaultClient, baseURL: samcartAPIBaseURL}
}

type samcartRoute struct {
	path   string
	list   bool
	output string
}

var samcartRoutes = map[string]samcartRoute{
	"samcart.list_customers":     {path: "/customers", list: true, output: "customers"},
	"samcart.get_customer":       {path: "/customers/:id", output: "customer"},
	"samcart.list_products":      {path: "/products", list: true, output: "products"},
	"samcart.get_product":        {path: "/products/:id", output: "product"},
	"samcart.list_orders":        {path: "/orders", list: true, output: "orders"},
	"samcart.get_order":          {path: "/orders/:id", output: "order"},
	"samcart.list_subscriptions": {path: "/subscriptions", list: true, output: "subscriptions"},
	"samcart.get_subscription":   {path: "/subscriptions/:id", output: "subscription"},
}

func (e *samcartExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := samcartRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "SamCart", providers.APIKeyHeader("sc-api", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.path
	query := url.Values{}
	if strings.Contains(path, ":id") {
		id := providers.ProviderStringValue(input["id"])
		if strings.TrimSpace(id) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "id must be a non-empty value.")
		}
		path = strings.Replace(path, ":id", url.PathEscape(id), 1)
	} else {
		for key, value := range input {
			if value == nil {
				continue
			}
			text := providers.ProviderStringValue(value)
			if strings.TrimSpace(text) != "" {
				query.Set(key, text)
			}
		}
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     providers.ProviderURL(e.baseURL, path, query),
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	record, err := providers.ProviderJSONObject(raw, "SamCart")
	if err != nil {
		if status < 200 || status >= 300 {
			return nil, providers.ProviderRedactError(providers.ProviderUpstreamError(raw, status, secret, "SamCart"), secret)
		}
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderUpstreamError(raw, status, secret, "SamCart"), secret)
	}
	if route.list {
		if _, ok := record["data"].([]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "SamCart %s response did not include a data array.", route.output)
		}
		return record, nil
	}
	return record, nil
}
