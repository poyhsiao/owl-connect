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

const unsplashAPIBaseURL = "https://api.unsplash.com"

type UnsplashRoute struct {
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

var unsplashRequiredFields = map[string][]string{
	"unsplash.get_photo":        []string{"id"},
	"unsplash.get_random_photo": nil,
	"unsplash.get_topic_photos": []string{"topicIdOrSlug"},
	"unsplash.list_photos":      nil,
	"unsplash.list_topics":      nil,
	"unsplash.search_photos":    []string{"query"},
}

var unsplashRoutes = map[string]UnsplashRoute{
	"unsplash.get_photo": {
		Method:   "GET",
		Path:     "/photos/{id}",
		PathKeys: []string{"id"},
	},
	"unsplash.get_random_photo": {
		Method: "GET",
		Path:   "/photos/random",
		Query:  []string{"query", "username", "orientation", "count"},
		QueryMap: map[string]string{
			"content_filter": "contentFilter",
		},
		QueryCSV: []string{"collections", "topics"},
	},
	"unsplash.get_topic_photos": {
		Method:   "GET",
		Path:     "/topics/{topicIdOrSlug}/photos",
		PathKeys: []string{"topicIdOrSlug"},
		Query:    []string{"page", "orientation"},
		QueryMap: map[string]string{
			"order_by": "orderBy",
			"per_page": "perPage",
		},
	},
	"unsplash.list_photos": {
		Method: "GET",
		Path:   "/photos",
		Query:  []string{"page"},
		QueryMap: map[string]string{
			"order_by": "orderBy",
			"per_page": "perPage",
		},
	},
	"unsplash.list_topics": {
		Method: "GET",
		Path:   "/topics",
		Query:  []string{"page"},
		QueryMap: map[string]string{
			"order_by": "orderBy",
			"per_page": "perPage",
		},
	},
	"unsplash.search_photos": {
		Method: "GET",
		Path:   "/search/photos",
		Query:  []string{"query", "page", "color", "orientation"},
		QueryMap: map[string]string{
			"content_filter": "contentFilter",
			"order_by":       "orderBy",
			"per_page":       "perPage",
		},
		QueryCSV: []string{"collections"},
	},
}

type UnsplashExecutor struct {
	client  *http.Client
	baseURL string
}

func NewUnsplashExecutor() *UnsplashExecutor {
	return &UnsplashExecutor{client: http.DefaultClient, baseURL: unsplashAPIBaseURL}
}

func (e *UnsplashExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := unsplashRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "unsplash", true)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range unsplashRequiredFields[req.ActionID] {
		if err := unsplashRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := unsplashRequireField(input, field); err != nil {
			return nil, err
		}
	}

	if req.ActionID == "unsplash.get_random_photo" && providers.ProviderOptionalString(input, "query") != "" {
		if input["collections"] != nil || input["topics"] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "query cannot be combined with collections or topics.")
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := unsplashPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := unsplashPathValue(input, key)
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
	headers := map[string]string{"accept": "application/json", "authorization": "Client-ID " + secret}
	headers["accept-version"] = "v1"

	body, err := unsplashBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, unsplashErrorMessage(raw)), secret)

	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "unsplash"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "unsplash"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func unsplashBuildBody(input map[string]any, route UnsplashRoute, secret string) (any, error) {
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

func unsplashRequireField(input map[string]any, name string) error {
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

func unsplashPathValue(input map[string]any, name string) (string, error) {
	if err := unsplashRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func unsplashStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func unsplashErrorMessage(raw []byte) string {
	if message := providers.ProviderJSONErrorMessage(raw, "error", "message"); message != "" {
		return message
	}
	var payload map[string]any
	if json.Unmarshal(raw, &payload) == nil {
		if items, ok := payload["errors"].([]any); ok {
			for _, item := range items {
				if message := strings.TrimSpace(providers.ProviderStringValue(item)); message != "" {
					return message
				}
			}
		}
	}
	return ""
}
