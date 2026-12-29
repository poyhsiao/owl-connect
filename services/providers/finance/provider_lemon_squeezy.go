package finance

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const lemonSqueezyAPIBaseURL = "https://api.lemonsqueezy.com/v1"

type lemonSqueezyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLemonSqueezyExecutor() *lemonSqueezyExecutor {
	return &lemonSqueezyExecutor{client: http.DefaultClient, baseURL: lemonSqueezyAPIBaseURL}
}

func (e *lemonSqueezyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if _, ok := lemonSqueezyActionSpecs[req.ActionID]; !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Lemon Squeezy", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	spec := lemonSqueezyActionSpecs[req.ActionID]

	path := spec.path
	if spec.idParam != "" {
		id, err := providers.ProviderInputString(req.Input, spec.idParam)
		if err != nil {
			return nil, err
		}
		path += "/" + providers.JSEncode(id)
	}
	query := url.Values{}
	for _, field := range spec.queryFields {
		lemonSqueezyQuery(query, req.Input, field.input, field.param)
	}
	var body any
	switch req.ActionID {
	case "lemon_squeezy.create_customer":
		storeID, err := lemonSqueezyIntInput(req.Input, "storeId")
		if err != nil {
			return nil, err
		}
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		email, err := providers.ProviderInputString(req.Input, "email")
		if err != nil {
			return nil, err
		}
		attributes := map[string]any{"name": name, "email": email}
		for _, field := range []string{"city", "region", "country"} {
			if value := providers.ProviderOptionalString(req.Input, field); value != "" {
				attributes[field] = value
			}
		}
		body = map[string]any{"data": map[string]any{
			"type": "customers", "attributes": attributes,
			"relationships": map[string]any{"store": map[string]any{"data": map[string]any{"type": "stores", "id": fmt.Sprintf("%d", storeID)}}},
		}}
	case "lemon_squeezy.update_customer":
		attributes := lemonSqueezyAttributes(req.Input, []string{"name", "email", "city", "region", "country"}, "customer attribute")
		if attributes == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "At least one customer attribute must be provided.")
		}
		body = map[string]any{"data": map[string]any{
			"type": "customers", "id": req.Input["customerId"], "attributes": attributes,
		}}
	case "lemon_squeezy.create_webhook":
		storeID, err := lemonSqueezyIntInput(req.Input, "storeId")
		if err != nil {
			return nil, err
		}
		attributes := map[string]any{"events": req.Input["events"]}
		for _, field := range []string{"url", "secret"} {
			if value := providers.ProviderOptionalString(req.Input, field); value != "" {
				attributes[field] = value
			}
		}
		body = map[string]any{"data": map[string]any{
			"type": "webhooks", "attributes": attributes,
			"relationships": map[string]any{"store": map[string]any{"data": map[string]any{"type": "stores", "id": fmt.Sprintf("%d", storeID)}}},
		}}
	case "lemon_squeezy.update_webhook":
		attributes := map[string]any{}
		if _, ok := req.Input["storeId"]; ok {
			id, err := lemonSqueezyIntInput(req.Input, "storeId")
			if err != nil {
				return nil, err
			}
			attributes["store_id"] = id
		}
		if value := providers.ProviderOptionalString(req.Input, "url"); value != "" {
			attributes["url"] = value
		}
		if value := providers.ProviderOptionalString(req.Input, "secret"); value != "" {
			attributes["secret"] = value
		}
		if value, ok := req.Input["events"]; ok {
			attributes["events"] = value
		}
		if len(attributes) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "At least one webhook attribute must be provided.")
		}
		body = map[string]any{"data": map[string]any{
			"type": "webhooks", "id": req.Input["webhookId"], "attributes": attributes,
		}}
	}

	payload, err := e.request(ctx, auth, secret, spec.method, path, query, body)
	if err != nil {
		return nil, err
	}
	if spec.deleteAck {
		return map[string]any{"success": true, "message": "The webhook was deleted."}, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Lemon Squeezy response must be a JSON object.")
	}
	return lemonSqueezyResult(spec.resultKey, spec.isList, record), nil
}

type lemonSqueezyField struct{ input, param string }

type lemonSqueezyActionSpec struct {
	method      string
	path        string
	idParam     string
	resultKey   string
	isList      bool
	deleteAck   bool
	queryFields []lemonSqueezyField
}

var lemonSqueezyActionSpecs = map[string]lemonSqueezyActionSpec{
	"lemon_squeezy.retrieve_authenticated_user": {method: http.MethodGet, path: "/users/me", resultKey: "user"},
	"lemon_squeezy.list_stores":                 {method: http.MethodGet, path: "/stores", resultKey: "stores", isList: true},
	"lemon_squeezy.retrieve_store":              {method: http.MethodGet, path: "/stores", idParam: "storeId", resultKey: "store"},
	"lemon_squeezy.list_products": {method: http.MethodGet, path: "/products", resultKey: "products", isList: true, queryFields: []lemonSqueezyField{
		{"storeId", "filter[store_id]"}, {"pageNumber", "page[number]"}, {"pageSize", "page[size]"},
	}},
	"lemon_squeezy.list_variants": {method: http.MethodGet, path: "/variants", resultKey: "variants", isList: true, queryFields: []lemonSqueezyField{
		{"productId", "filter[product_id]"}, {"status", "filter[status]"}, {"pageNumber", "page[number]"}, {"pageSize", "page[size]"},
	}},
	"lemon_squeezy.list_orders": {method: http.MethodGet, path: "/orders", resultKey: "orders", isList: true, queryFields: []lemonSqueezyField{
		{"storeId", "filter[store_id]"}, {"userEmail", "filter[user_email]"}, {"orderNumber", "filter[order_number]"},
		{"pageNumber", "page[number]"}, {"pageSize", "page[size]"},
	}},
	"lemon_squeezy.list_subscriptions": {method: http.MethodGet, path: "/subscriptions", resultKey: "subscriptions", isList: true, queryFields: []lemonSqueezyField{
		{"storeId", "filter[store_id]"}, {"orderId", "filter[order_id]"}, {"orderItemId", "filter[order_item_id]"},
		{"productId", "filter[product_id]"}, {"variantId", "filter[variant_id]"}, {"userEmail", "filter[user_email]"},
		{"status", "filter[status]"}, {"pageNumber", "page[number]"}, {"pageSize", "page[size]"},
	}},
	"lemon_squeezy.list_customers": {method: http.MethodGet, path: "/customers", resultKey: "customers", isList: true, queryFields: []lemonSqueezyField{
		{"storeId", "filter[store_id]"}, {"email", "filter[email]"}, {"pageNumber", "page[number]"}, {"pageSize", "page[size]"},
	}},
	"lemon_squeezy.retrieve_customer": {method: http.MethodGet, path: "/customers", idParam: "customerId", resultKey: "customer"},
	"lemon_squeezy.create_customer":   {method: http.MethodPost, path: "/customers", resultKey: "customer"},
	"lemon_squeezy.update_customer":   {method: http.MethodPatch, path: "/customers", idParam: "customerId", resultKey: "customer"},
	"lemon_squeezy.list_webhooks": {method: http.MethodGet, path: "/webhooks", resultKey: "webhooks", isList: true, queryFields: []lemonSqueezyField{
		{"storeId", "filter[store_id]"}, {"pageNumber", "page[number]"}, {"pageSize", "page[size]"},
	}},
	"lemon_squeezy.retrieve_webhook": {method: http.MethodGet, path: "/webhooks", idParam: "webhookId", resultKey: "webhook"},
	"lemon_squeezy.create_webhook":   {method: http.MethodPost, path: "/webhooks", resultKey: "webhook"},
	"lemon_squeezy.update_webhook":   {method: http.MethodPatch, path: "/webhooks", idParam: "webhookId", resultKey: "webhook"},
	"lemon_squeezy.delete_webhook":   {method: http.MethodDelete, path: "/webhooks", idParam: "webhookId", deleteAck: true},
}

func (e *lemonSqueezyExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, method, path string, query url.Values, body any) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var rawBody string
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		rawBody = string(encoded)
	}
	headers := map[string]string{"accept": "application/json", auth.HeaderName: auth.HeaderValue}
	if body != nil {
		headers["content-type"] = "application/vnd.api+json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, RawBody: rawBody,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status == http.StatusNoContent || strings.TrimSpace(string(raw)) == "" {
		if status < 200 || status >= 300 {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, ""), secret)
		}
		return nil, nil
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		if status < 200 || status >= 300 {
			payload = strings.TrimSpace(string(raw))
		} else {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Lemon Squeezy response was not valid JSON.")
		}
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(lemonSqueezyErrorMessage(payload, status), secret)
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	return payload, nil
}

func lemonSqueezyErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		if errors, ok := record["errors"].([]any); ok {
			for _, item := range errors {
				if detail, ok := item.(map[string]any); ok {
					if text := providers.ProviderOptionalString(detail, "detail"); text != "" {
						return text
					}
				}
			}
		}
	}
	if text, ok := payload.(string); ok {
		return text
	}
	return ""
}

func lemonSqueezyResult(key string, isList bool, payload map[string]any) map[string]any {
	result := map[string]any{}
	data := payload["data"]
	if isList {
		items, _ := data.([]any)
		if items == nil {
			items = []any{}
		}
		result[key] = items
	} else {
		result[key] = data
	}
	for _, meta := range []string{"meta", "links", "jsonapi"} {
		if value, ok := payload[meta]; ok {
			result[meta] = value
		}
	}
	return result
}

func lemonSqueezyQuery(query url.Values, input map[string]any, inputKey, param string) {
	if value, ok := input[inputKey]; ok && value != nil {
		text := providers.ProviderStringValue(value)
		if text != "" {
			query.Set(param, text)
		}
	}
}

func lemonSqueezyIntInput(input map[string]any, key string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, key)
	if !ok || err != nil || value < 1 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", key)
	}
	return value, nil
}

func lemonSqueezyAttributes(input map[string]any, fields []string, label string) map[string]any {
	attributes := map[string]any{}
	for _, field := range fields {
		if value := providers.ProviderOptionalString(input, field); value != "" {
			attributes[field] = value
		}
	}
	if len(attributes) == 0 {
		return nil
	}
	return attributes
}
