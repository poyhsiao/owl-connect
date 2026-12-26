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

const (
	stripeAPIBaseURL  = "https://api.stripe.com"
	stripeAPIVersion  = "2024-06-20"
	stripeAccountPath = "/v1/account"
)

type stripeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewStripeExecutor() *stripeExecutor {
	return &stripeExecutor{client: http.DefaultClient, baseURL: stripeAPIBaseURL}
}

type stripeRoute struct {
	method    string
	path      string
	outputKey string
	mode      string
	idField   string
}

var stripeRoutes = map[string]stripeRoute{
	"stripe.identify_account": {method: http.MethodGet, path: stripeAccountPath, mode: "identify"},
	"stripe.create_customer":  {method: http.MethodPost, path: "/v1/customers", outputKey: "customer", mode: "mutation"},
	"stripe.update_customer":  {method: http.MethodPost, path: "/v1/customers/%s", outputKey: "customer", mode: "mutation", idField: "customerId"},
	"stripe.get_customer":     {method: http.MethodGet, path: "/v1/customers/%s", outputKey: "customer", mode: "mutation", idField: "customerId"},
	"stripe.list_customers":   {method: http.MethodGet, path: "/v1/customers", outputKey: "customers", mode: "list"},
	"stripe.search_customers": {method: http.MethodGet, path: "/v1/customers/search", outputKey: "customers", mode: "list"},
	"stripe.delete_customer":  {method: http.MethodDelete, path: "/v1/customers/%s", mode: "delete", idField: "customerId"},
	"stripe.create_product":   {method: http.MethodPost, path: "/v1/products", outputKey: "product", mode: "mutation"},
	"stripe.update_product":   {method: http.MethodPost, path: "/v1/products/%s", outputKey: "product", mode: "mutation", idField: "productId"},
	"stripe.get_product":      {method: http.MethodGet, path: "/v1/products/%s", outputKey: "product", mode: "mutation", idField: "productId"},
	"stripe.list_products":    {method: http.MethodGet, path: "/v1/products", outputKey: "products", mode: "list"},
	"stripe.search_products":  {method: http.MethodGet, path: "/v1/products/search", outputKey: "products", mode: "list"},
	"stripe.delete_product":   {method: http.MethodDelete, path: "/v1/products/%s", mode: "delete", idField: "productId"},
	"stripe.create_price":     {method: http.MethodPost, path: "/v1/prices", outputKey: "price", mode: "price_create"},
	"stripe.update_price":     {method: http.MethodPost, path: "/v1/prices/%s", outputKey: "price", mode: "mutation", idField: "priceId"},
	"stripe.get_price":        {method: http.MethodGet, path: "/v1/prices/%s", outputKey: "price", mode: "mutation", idField: "priceId"},
	"stripe.list_prices":      {method: http.MethodGet, path: "/v1/prices", outputKey: "prices", mode: "list"},
	"stripe.search_prices":    {method: http.MethodGet, path: "/v1/prices/search", outputKey: "prices", mode: "list"},
}

func (e *stripeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Stripe", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	route, ok := stripeRoutes[req.ActionID]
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
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required", route.idField)
		}
		path = strings.Replace(path, "%s", providers.JSEncode(id), 1)
	}
	headers := map[string]string{
		auth.HeaderName:  auth.HeaderValue,
		"accept":         "application/json",
		"stripe-version": stripeAPIVersion,
	}
	call := providers.ProviderCall{Method: route.method, Headers: headers}
	body := input
	if route.idField != "" {
		body = stripeOmitKeys(input, route.idField)
	}
	if route.mode == "price_create" {
		_, hasProduct := input["product"]
		_, hasProductData := input["product_data"]
		if !hasProduct && !hasProductData {
			return nil, contract.Errorf(contract.ErrInvalidInput, "create_price requires product or product_data")
		}
		_, hasUnitAmount := input["unit_amount"]
		_, hasUnitAmountDecimal := input["unit_amount_decimal"]
		_, hasCustom := input["custom_unit_amount"]
		if !hasUnitAmount && !hasUnitAmountDecimal && !hasCustom {
			return nil, contract.Errorf(contract.ErrInvalidInput, "create_price requires unit_amount or unit_amount_decimal")
		}
		if hasCustom && (hasUnitAmount || hasUnitAmountDecimal) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "create_price custom_unit_amount cannot be used with unit_amount or unit_amount_decimal")
		}
	}
	switch route.method {
	case http.MethodGet:
		if route.mode == "list" {
			query := url.Values{}
			stripeAppendParams(query, body, "")
			call.URL = e.baseURL + path
			if len(query) > 0 {
				call.URL += "?" + query.Encode()
			}
		} else {
			call.URL = e.baseURL + path
		}
	case http.MethodPost:
		call.URL = e.baseURL + path
		form := url.Values{}
		stripeAppendParams(form, body, "")
		call.Form = form
		headers["content-type"] = "application/x-www-form-urlencoded;charset=UTF-8"
	case http.MethodDelete:
		call.URL = e.baseURL + path
	}

	raw, status, err := providers.ProviderRESTCall(ctx, e.client, call, "Stripe", secret, true)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNoContent || strings.TrimSpace(string(raw)) == "" {
		return map[string]any{}, nil
	}
	payload, err := providers.ProviderJSONObjectExact(raw, "Stripe response")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	switch route.mode {
	case "identify":
		return map[string]any{
			"account":         payload,
			"accountId":       providers.ProviderNullableString(payload["id"]),
			"email":           providers.ProviderNullableString(payload["email"]),
			"country":         providers.ProviderNullableString(payload["country"]),
			"defaultCurrency": providers.ProviderNullableString(payload["default_currency"]),
		}, nil
	case "mutation":
		return map[string]any{route.outputKey: payload}, nil
	case "list":
		return map[string]any{route.outputKey: payload}, nil
	case "delete":
		return map[string]any{
			"deleted": payload["deleted"] == true,
			"object":  stripeStringOr(payload["object"], "unknown"),
			"id":      stripeStringOr(payload["id"], "unknown"),
			"raw":     payload,
		}, nil
	default:
		return map[string]any{route.outputKey: payload}, nil
	}
}

func stripeOmitKeys(input map[string]any, omit string) map[string]any {
	result := make(map[string]any, len(input))
	for key, value := range input {
		if key != omit {
			result[key] = value
		}
	}
	return result
}

func stripeStringOr(value any, fallback string) string {
	if text, ok := value.(string); ok && text != "" {
		return text
	}
	return fallback
}

func stripeAppendParams(params url.Values, value any, prefix string) {
	switch typed := value.(type) {
	case nil:
		return
	case string:
		if typed == "" || prefix == "" {
			return
		}
		params.Add(prefix, typed)
	case []any:
		for _, item := range typed {
			stripeAppendParams(params, item, prefix)
		}
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			next := key
			if prefix != "" {
				next = prefix + "[" + key + "]"
			}
			stripeAppendParams(params, typed[key], next)
		}
	default:
		if prefix != "" {
			params.Add(prefix, providers.ProviderQueryString(typed))
		}
	}
}
