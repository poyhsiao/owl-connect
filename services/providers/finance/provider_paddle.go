package finance

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const paddleAPIBaseURL = "https://api.paddle.com"

type paddleExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPaddleExecutor() *paddleExecutor {
	return &paddleExecutor{client: http.DefaultClient, baseURL: paddleAPIBaseURL}
}

type paddleRoute struct {
	entity   string
	path     string
	method   string
	id       bool
	required []string
	query    []string
	joined   []string
}

var paddleRoutes = map[string]paddleRoute{
	"paddle.list_products": {
		entity: "products", path: "/products", query: []string{"after", "per_page", "order_by", "type"},
		joined: []string{"id", "include", "status", "tax_category"},
	},
	"paddle.get_product":    {entity: "product", path: "/products/", method: http.MethodGet, id: true},
	"paddle.create_product": {entity: "product", path: "/products", method: http.MethodPost, required: []string{"name"}},
	"paddle.update_product": {entity: "product", path: "/products/", method: http.MethodPatch, id: true},
	"paddle.list_prices": {
		entity: "prices", path: "/prices", query: []string{"after", "per_page", "order_by", "recurring", "billing_cycle.interval", "billing_cycle.frequency", "type"},
		joined: []string{"id", "include", "product_id", "status"},
	},
	"paddle.get_price":    {entity: "price", path: "/prices/", method: http.MethodGet, id: true},
	"paddle.create_price": {entity: "price", path: "/prices", method: http.MethodPost, required: []string{"product_id", "description", "unit_price"}},
	"paddle.update_price": {entity: "price", path: "/prices/", method: http.MethodPatch, id: true},
	"paddle.list_customers": {
		entity: "customers", path: "/customers", query: []string{"after", "per_page", "order_by", "search"},
		joined: []string{"id", "email", "status"},
	},
	"paddle.get_customer":    {entity: "customer", path: "/customers/", method: http.MethodGet, id: true},
	"paddle.create_customer": {entity: "customer", path: "/customers", method: http.MethodPost, required: []string{"email"}},
	"paddle.update_customer": {entity: "customer", path: "/customers/", method: http.MethodPatch, id: true},
}

var paddleListKeys = map[string]string{
	"ids": "id", "include": "include", "status": "status", "taxCategory": "tax_category",
	"productIds": "product_id", "emails": "email",
}

var paddleScalarKeys = map[string]string{
	"after": "after", "perPage": "per_page", "orderBy": "order_by", "type": "type",
	"recurring": "recurring", "billingCycleInterval": "billing_cycle.interval",
	"billingCycleFrequency": "billing_cycle.frequency", "search": "search",
}

func (e *paddleExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := paddleRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Paddle", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, name := range route.required {
		if err := paddleValidateInput(input, name); err != nil {
			return nil, err
		}
	}
	path := route.path
	if route.id {
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		path += providers.JSEncode(id)
	}
	query := url.Values{}
	method := route.method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"}
	if strings.HasPrefix(req.ActionID, "paddle.list_") {
		for inputKey, queryKey := range paddleScalarKeys {
			if value, present := input[inputKey]; present && value != nil {
				query.Set(queryKey, providers.ProviderStringValue(value))
			}
		}
		for _, key := range route.joined {
			for inputKey, queryKey := range paddleListKeys {
				if queryKey == key {
					if items, _, err := providers.ProviderStringList(input, inputKey); err == nil && len(items) > 0 {
						query.Set(key, strings.Join(items, ","))
					}
				}
			}
		}
		if skip, ok, err := providers.ProviderOptionalBool(input, "skipCount"); err != nil {
			return nil, err
		} else if ok && skip {
			headers["Skip-Count"] = "true"
		}
	}
	call := providers.ProviderCall{Method: method, URL: e.baseURL + path, Headers: headers}
	if len(query) > 0 {
		call.URL += "?" + query.Encode()
	}
	if method == http.MethodPost || method == http.MethodPatch {
		body := providers.ProviderCompactMap(input)
		delete(body, "id")
		call.Body = body
		call.Headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(paddleStatusError(status, payload), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Paddle returned an invalid JSON payload."), secret)
	}
	if strings.HasPrefix(req.ActionID, "paddle.list_") {
		data, _ := record["data"].([]any)
		meta, _ := record["meta"].(map[string]any)
		if data == nil {
			data = []any{}
		}
		if meta == nil {
			meta = map[string]any{}
		}
		return map[string]any{"data": data, "meta": meta}, nil
	}
	data, _ := record["data"].(map[string]any)
	meta, _ := record["meta"].(map[string]any)
	if meta == nil {
		meta = map[string]any{}
	}

	return map[string]any{route.entity: data, "meta": meta}, nil
}

func paddleValidateInput(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", name)
		}
	}

	return nil
}

func paddleStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}
