package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const whopAPIBaseURL = "https://api.whop.com/api/v1"

type WhopRoute struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var whopRequiredFields = map[string][]string{
	"whop.get_authorized_user":   nil,
	"whop.get_company":           nil,
	"whop.get_membership":        nil,
	"whop.get_product":           nil,
	"whop.list_authorized_users": nil,
	"whop.list_companies":        nil,
	"whop.list_memberships":      []string{"company_id"},
	"whop.list_products":         []string{"company_id"},
}

var whopRoutes = map[string]WhopRoute{
	"whop.get_authorized_user": {
		Method:   "GET",
		Path:     "/authorized_users/{id}",
		PathKeys: []string{"id"},
	},
	"whop.get_company": {
		Method:   "GET",
		Path:     "/companies/{id}",
		PathKeys: []string{"id"},
	},
	"whop.get_membership": {
		Method:   "GET",
		Path:     "/memberships/{id}",
		PathKeys: []string{"id"},
	},
	"whop.get_product": {
		Method:   "GET",
		Path:     "/products/{id}",
		PathKeys: []string{"id"},
	},
	"whop.list_authorized_users": {
		Method: "GET",
		Path:   "/authorized_users",
		Query:  []string{"after", "before", "first", "last", "company_id", "user_id", "role", "created_before", "created_after"},
	},
	"whop.list_companies": {
		Method: "GET",
		Path:   "/companies",
		Query:  []string{"after", "before", "first", "last", "parent_company_id", "direction", "created_before", "created_after"},
	},
	"whop.list_memberships": {
		Method: "GET",
		Path:   "/memberships",
		Query:  []string{"after", "before", "first", "last", "company_id", "direction", "order", "created_before", "created_after"},
	},
	"whop.list_products": {
		Method: "GET",
		Path:   "/products",
		Query:  []string{"company_id", "direction", "order", "first", "after", "last", "before"},
	},
}

type WhopExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWhopExecutor() *WhopExecutor {
	return &WhopExecutor{client: http.DefaultClient, baseURL: whopAPIBaseURL}
}

func (e *WhopExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := whopRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "whop", true)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range whopRequiredFields[req.ActionID] {
		if err := whopRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := whopRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := whopPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := whopPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}
	for _, key := range whopArrayQueryKeys[req.ActionID] {
		if value, ok := input[key]; ok && value != nil {
			items, err := providers.ProviderStringSlice(value, key)
			if err != nil {
				return nil, providers.ProviderRedactError(err, secret)
			}
			for _, item := range items {
				query.Add(key, item)
			}
		}
	}

	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + secret}
	headers["api-version-date"] = "2026-07-01"

	body, err := whopBuildBody(input, route, secret)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "whop"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "whop"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func whopBuildBody(input map[string]any, route WhopRoute, secret string) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}

	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func whopRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func whopPathValue(input map[string]any, name string) (string, error) {
	if err := whopRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func whopStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

var whopArrayQueryKeys = map[string][]string{
	"whop.list_products":    {"visibilities", "access_pass_types"},
	"whop.list_memberships": {"product_ids", "statuses", "cancel_options", "plan_ids", "user_ids", "promo_code_ids"},
}
