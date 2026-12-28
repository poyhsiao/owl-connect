package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const umamiAPIBaseURL = "https://api.umami.is"

type UmamiRoute struct {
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

var umamiRequiredFields = map[string][]string{
	"umami.get_current_user":  nil,
	"umami.get_metrics":       []string{"websiteId", "startAt", "endAt", "timezone", "type"},
	"umami.get_pageviews":     []string{"websiteId", "startAt", "endAt", "timezone"},
	"umami.get_realtime":      []string{"websiteId"},
	"umami.get_website":       []string{"websiteId"},
	"umami.get_website_stats": []string{"websiteId", "startAt", "endAt", "timezone"},
	"umami.list_events":       []string{"websiteId", "startAt", "endAt", "timezone"},
	"umami.list_websites":     nil,
}

var umamiRoutes = map[string]UmamiRoute{
	"umami.get_current_user": {
		Method: "GET",
		Path:   "/api/me",
	},
	"umami.get_metrics": {
		Method:   "GET",
		Path:     "/api/websites/{websiteId}/metrics",
		PathKeys: []string{"websiteId"},
		Query:    []string{"startAt", "endAt", "timezone", "url", "referrer", "title", "host", "os", "browser", "device", "country", "region", "city", "type", "limit"},
	},
	"umami.get_pageviews": {
		Method:   "GET",
		Path:     "/api/websites/{websiteId}/pageviews",
		PathKeys: []string{"websiteId"},
		Query:    []string{"startAt", "endAt", "timezone", "url", "referrer", "title", "host", "os", "browser", "device", "country", "region", "city", "unit"},
	},
	"umami.get_realtime": {
		Method:   "GET",
		Path:     "/api/realtime/{websiteId}",
		PathKeys: []string{"websiteId"},
	},
	"umami.get_website": {
		Method:   "GET",
		Path:     "/api/websites/{websiteId}",
		PathKeys: []string{"websiteId"},
	},
	"umami.get_website_stats": {
		Method:   "GET",
		Path:     "/api/websites/{websiteId}/stats",
		PathKeys: []string{"websiteId"},
		Query:    []string{"startAt", "endAt", "timezone", "url", "referrer", "title", "host", "os", "browser", "device", "country", "region", "city"},
	},
	"umami.list_events": {
		Method:   "GET",
		Path:     "/api/websites/{websiteId}/events",
		PathKeys: []string{"websiteId"},
		Query:    []string{"startAt", "endAt", "timezone", "url", "referrer", "title", "host", "os", "browser", "device", "country", "region", "city", "query", "page", "pageSize"},
	},
	"umami.list_websites": {
		Method: "GET",
		Path:   "/api/websites",
		Query:  []string{"query", "page", "pageSize"},
	},
}

type UmamiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewUmamiExecutor() *UmamiExecutor {
	return &UmamiExecutor{client: http.DefaultClient, baseURL: umamiAPIBaseURL}
}

func (e *UmamiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := umamiRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "umami", true)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range umamiRequiredFields[req.ActionID] {
		if err := umamiRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := umamiRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := umamiPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := umamiPathValue(input, key)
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

	body, err := umamiBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(umamiStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "umami"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "umami"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func umamiBuildBody(input map[string]any, route UmamiRoute, secret string) (any, error) {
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

func umamiRequireField(input map[string]any, name string) error {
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

func umamiPathValue(input map[string]any, name string) (string, error) {
	if err := umamiRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func umamiStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
