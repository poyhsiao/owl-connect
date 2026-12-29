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

const unirateapiAPIBaseURL = "https://api.unirateapi.com/api"

type UnirateapiRoute struct {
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

var unirateapiRequiredFields = map[string][]string{
	"unirateapi.convert":               []string{"to"},
	"unirateapi.get_historical_limits": nil,
	"unirateapi.get_historical_rates":  []string{"date"},
	"unirateapi.get_rates":             nil,
	"unirateapi.get_timeseries":        []string{"start_date", "end_date"},
	"unirateapi.list_currencies":       nil,
}

var unirateapiRoutes = map[string]UnirateapiRoute{
	"unirateapi.convert": {
		Method: "GET",
		Path:   "/convert",
		Query:  []string{"amount"},
	},
	"unirateapi.get_historical_limits": {
		Method: "GET",
		Path:   "/historical/limits",
	},
	"unirateapi.get_historical_rates": {
		Method: "GET",
		Path:   "/historical/rates",
		Query:  []string{"date", "amount"},
	},
	"unirateapi.get_rates": {
		Method: "GET",
		Path:   "/rates",
		Query:  []string{"amount"},
	},
	"unirateapi.get_timeseries": {
		Method: "GET",
		Path:   "/historical/timeseries",
		Query:  []string{"start_date", "end_date", "amount"},
	},
	"unirateapi.list_currencies": {
		Method: "GET",
		Path:   "/currencies",
	},
}

type UnirateapiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewUnirateapiExecutor() *UnirateapiExecutor {
	return &UnirateapiExecutor{client: http.DefaultClient, baseURL: unirateapiAPIBaseURL}
}

func (e *UnirateapiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := unirateapiRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "unirateapi", true)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range unirateapiRequiredFields[req.ActionID] {
		if err := unirateapiRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := unirateapiRequireField(input, field); err != nil {
			return nil, err
		}
	}

	if req.ActionID == "unirateapi.get_timeseries" && providers.ProviderStringValue(input["start_date"]) > providers.ProviderStringValue(input["end_date"]) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "start_date must not be after end_date.")
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := unirateapiPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := unirateapiPathValue(input, key)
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

	query.Set("format", "json")
	for _, key := range []string{"from", "to", "base"} {
		if value := providers.ProviderOptionalString(input, key); value != "" {
			query.Set(key, strings.ToUpper(value))
		}
	}
	if currencies, ok := input["currencies"].([]any); ok {
		parts := make([]string, 0, len(currencies))
		for _, item := range currencies {
			parts = append(parts, strings.ToUpper(providers.ProviderStringValue(item)))
		}
		query.Set("currencies", strings.Join(parts, ","))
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
	query.Set("api_key", secret)

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json"}

	body, err := unirateapiBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(unirateapiStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "unirateapi"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "unirateapi"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func unirateapiBuildBody(input map[string]any, route UnirateapiRoute, secret string) (any, error) {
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

func unirateapiRequireField(input map[string]any, name string) error {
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

func unirateapiPathValue(input map[string]any, name string) (string, error) {
	if err := unirateapiRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func unirateapiStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
