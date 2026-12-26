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

const ynabAPIBaseURL = "https://api.ynab.com/v1"

type YnabRoute struct {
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

var ynabRequiredFields = map[string][]string{
	"ynab.get_account":        nil,
	"ynab.get_category":       nil,
	"ynab.get_month":          nil,
	"ynab.get_month_category": nil,
	"ynab.get_payee":          nil,
	"ynab.get_plan":           []string{"plan_id"},
	"ynab.get_plan_settings":  nil,
	"ynab.get_transaction":    nil,
	"ynab.get_user":           nil,
	"ynab.list_accounts":      []string{"plan_id"},
	"ynab.list_categories":    []string{"plan_id"},
	"ynab.list_months":        []string{"plan_id"},
	"ynab.list_payees":        []string{"plan_id"},
	"ynab.list_plans":         nil,
	"ynab.list_transactions":  []string{"plan_id"},
}

var ynabRoutes = map[string]YnabRoute{
	"ynab.get_account": {
		Method:   "GET",
		Path:     "/plans/{plan_id}/accounts/{account_id}",
		PathKeys: []string{"plan_id", "account_id"},
	},
	"ynab.get_category": {
		Method:   "GET",
		Path:     "/plans/{plan_id}/categories/{category_id}",
		PathKeys: []string{"plan_id", "category_id"},
	},
	"ynab.get_month": {
		Method:   "GET",
		Path:     "/plans/{plan_id}/months/{month}",
		PathKeys: []string{"plan_id", "month"},
	},
	"ynab.get_month_category": {
		Method:   "GET",
		Path:     "/plans/{plan_id}/months/{month}/categories/{category_id}",
		PathKeys: []string{"plan_id", "month", "category_id"},
	},
	"ynab.get_payee": {
		Method:   "GET",
		Path:     "/plans/{plan_id}/payees/{payee_id}",
		PathKeys: []string{"plan_id", "payee_id"},
	},
	"ynab.get_plan": {
		Method:   "GET",
		Path:     "/plans/{plan_id}",
		PathKeys: []string{"plan_id"},
		Query:    []string{"last_knowledge_of_server"},
	},
	"ynab.get_plan_settings": {
		Method:   "GET",
		Path:     "/plans/{plan_id}/settings",
		PathKeys: []string{"plan_id"},
	},
	"ynab.get_transaction": {
		Method:   "GET",
		Path:     "/plans/{plan_id}/transactions/{transaction_id}",
		PathKeys: []string{"plan_id", "transaction_id"},
	},
	"ynab.get_user": {
		Method: "GET",
		Path:   "/user",
	},
	"ynab.list_accounts": {
		Method:   "GET",
		Path:     "/plans/{plan_id}/accounts",
		PathKeys: []string{"plan_id"},
		Query:    []string{"last_knowledge_of_server"},
	},
	"ynab.list_categories": {
		Method:   "GET",
		Path:     "/plans/{plan_id}/categories",
		PathKeys: []string{"plan_id"},
		Query:    []string{"last_knowledge_of_server"},
	},
	"ynab.list_months": {
		Method:   "GET",
		Path:     "/plans/{plan_id}/months",
		PathKeys: []string{"plan_id"},
		Query:    []string{"last_knowledge_of_server"},
	},
	"ynab.list_payees": {
		Method:   "GET",
		Path:     "/plans/{plan_id}/payees",
		PathKeys: []string{"plan_id"},
		Query:    []string{"last_knowledge_of_server"},
	},
	"ynab.list_plans": {
		Method: "GET",
		Path:   "/plans",
		Query:  []string{"include_accounts"},
	},
	"ynab.list_transactions": {
		Method:   "GET",
		Path:     "/plans/{plan_id}/transactions",
		PathKeys: []string{"plan_id"},
		Query:    []string{"since_date", "until_date", "type", "last_knowledge_of_server"},
	},
}

type YnabExecutor struct {
	client  *http.Client
	baseURL string
}

func NewYnabExecutor() *YnabExecutor {
	return &YnabExecutor{client: http.DefaultClient, baseURL: ynabAPIBaseURL}
}

func (e *YnabExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := ynabRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "ynab", true)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range ynabRequiredFields[req.ActionID] {
		if err := ynabRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := ynabRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path
	for _, key := range route.PathKeys {
		value, err := ynabPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := ynabPathValue(input, key)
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

	body, err := ynabBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderJSONErrorMessage(raw, "detail", "name", "error")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "ynab"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "ynab"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func ynabBuildBody(input map[string]any, route YnabRoute, secret string) (any, error) {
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

func ynabRequireField(input map[string]any, name string) error {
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

func ynabPathValue(input map[string]any, name string) (string, error) {
	if err := ynabRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func ynabStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
