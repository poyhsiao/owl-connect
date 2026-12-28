package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const yoplanningAPIBaseURL = "https://yoplanning.pro/api/v3.1"

type YoplanningRoute struct {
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

var yoplanningRequiredFields = map[string][]string{
	"yoplanning.get_availability_details":    []string{"teamId", "availabilityId"},
	"yoplanning.get_online_product":          []string{"teamId", "productId"},
	"yoplanning.get_team":                    []string{"teamId"},
	"yoplanning.list_online_products":        []string{"teamId"},
	"yoplanning.list_product_availabilities": []string{"teamId", "productId"},
	"yoplanning.list_teams":                  nil,
}

var yoplanningRoutes = map[string]YoplanningRoute{
	"yoplanning.get_availability_details": {
		Method:   "GET",
		Path:     "/teams/{teamId}/availability-details/{availabilityId}/",
		PathKeys: []string{"teamId", "availabilityId"},
		QueryMap: map[string]string{
			"lang": "language",
		},
	},
	"yoplanning.get_online_product": {
		Method:   "GET",
		Path:     "/teams/{teamId}/online-products/{productId}/",
		PathKeys: []string{"teamId", "productId"},
	},
	"yoplanning.get_team": {
		Method:   "GET",
		Path:     "/teams/{teamId}/",
		PathKeys: []string{"teamId"},
	},
	"yoplanning.list_online_products": {
		Method:   "GET",
		Path:     "/teams/{teamId}/online-products/",
		PathKeys: []string{"teamId"},
		Query:    []string{"limit", "offset"},
		QueryMap: map[string]string{
			"end_date":        "endDate",
			"lang":            "language",
			"start_date":      "startDate",
			"sub_category_id": "subCategoryId",
		},
	},
	"yoplanning.list_product_availabilities": {
		Method:   "GET",
		Path:     "/teams/{teamId}/online-products/{productId}/availabilities/",
		PathKeys: []string{"teamId", "productId"},
		Query:    []string{"limit", "offset", "status"},
		QueryMap: map[string]string{
			"start_date__gt": "startDateAfter",
			"start_date__lt": "startDateBefore",
		},
	},
	"yoplanning.list_teams": {
		Method: "GET",
		Path:   "/teams/",
		Query:  []string{"limit", "offset"},
	},
}

type YoplanningExecutor struct {
	client  *http.Client
	baseURL string
}

func NewYoPlanningExecutor() *YoplanningExecutor {
	return &YoplanningExecutor{client: http.DefaultClient, baseURL: yoplanningAPIBaseURL}
}

func (e *YoplanningExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := yoplanningRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "yoplanning", true)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range yoplanningRequiredFields[req.ActionID] {
		if err := yoplanningRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := yoplanningRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path
	for _, key := range route.PathKeys {
		value, err := yoplanningPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := yoplanningPathValue(input, key)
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
	headers := map[string]string{"accept": "application/json", "authorization": "Token " + secret}

	body, err := yoplanningBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderJSONErrorMessage(raw, "detail", "message")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "yoplanning"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "yoplanning"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func yoplanningBuildBody(input map[string]any, route YoplanningRoute, secret string) (any, error) {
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

func yoplanningRequireField(input map[string]any, name string) error {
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

func yoplanningPathValue(input map[string]any, name string) (string, error) {
	if err := yoplanningRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func yoplanningStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
