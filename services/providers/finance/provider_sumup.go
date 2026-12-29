package finance

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const sumupAPIBaseURL = "https://api.sumup.com"

type sumupExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSumupExecutor() *sumupExecutor {
	return &sumupExecutor{client: http.DefaultClient, baseURL: sumupAPIBaseURL}
}

type sumupRoute struct {
	method    string
	path      string
	outputKey string
	idField   string
	bodyKeys  []string
	query     bool
}

var sumupRoutes = map[string]sumupRoute{
	"sumup.create_customer":          {method: http.MethodPost, path: "/v0.1/customers", outputKey: "customer"},
	"sumup.get_customer":             {method: http.MethodGet, path: "/v0.1/customers/%s", outputKey: "customer", idField: "customer_id"},
	"sumup.update_customer":          {method: http.MethodPut, path: "/v0.1/customers/%s", outputKey: "customer", idField: "customer_id", bodyKeys: []string{"personal_details"}},
	"sumup.list_payment_instruments": {method: http.MethodGet, path: "/v0.1/customers/%s/payment-instruments", outputKey: "payment_instruments", idField: "customer_id"},
	"sumup.create_checkout":          {method: http.MethodPost, path: "/v0.1/checkouts", outputKey: "checkout"},
	"sumup.get_checkout":             {method: http.MethodGet, path: "/v0.1/checkouts/%s", outputKey: "checkout", idField: "checkout_id"},
	"sumup.list_checkouts":           {method: http.MethodGet, path: "/v0.1/checkouts", outputKey: "checkouts", query: true},
	"sumup.deactivate_checkout":      {method: http.MethodDelete, path: "/v0.1/checkouts/%s", outputKey: "checkout", idField: "checkout_id"},
}

func (e *sumupExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "SumUp", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	route, ok := sumupRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.path
	if route.idField != "" {
		id, err := providers.ProviderInputString(input, route.idField)
		if err != nil {
			return nil, err
		}
		path = strings.Replace(path, "%s", providers.JSEncode(id), 1)
	}
	headers := map[string]string{
		auth.HeaderName: auth.HeaderValue,
		"accept":        "application/json",
		"content-type":  "application/json",
	}
	call := providers.ProviderCall{Method: route.method, Headers: headers}
	if route.query {
		query := url.Values{}
		keys := make([]string, 0, len(input))
		for key := range input {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if value := input[key]; value != nil {
				query.Set(key, providers.ProviderQueryString(value))
			}
		}
		call.URL = e.baseURL + path
		if len(query) > 0 {
			call.URL += "?" + query.Encode()
		}
	} else {
		call.URL = e.baseURL + path
		if route.method != http.MethodGet && route.method != http.MethodDelete {
			body := input
			if len(route.bodyKeys) > 0 {
				body = providers.ProviderPickMap(input, route.bodyKeys...)
			}
			call.Body = body
		}
	}
	raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "SumUp", secret, true)
	if err != nil {
		return nil, err
	}
	value, err := providers.ProviderJSONValueExact(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return map[string]any{route.outputKey: value}, nil
}
