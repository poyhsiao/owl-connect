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

const zigpollAPIBaseURL = "https://v1.zigpoll.com"

type ZigpollRoute struct {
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

var zigpollRequiredFields = map[string][]string{
	"zigpoll.generate_survey_link": []string{"pollId"},
	"zigpoll.get_current_user":     nil,
	"zigpoll.get_poll":             nil,
	"zigpoll.list_accounts":        nil,
	"zigpoll.list_participants":    nil,
	"zigpoll.list_polls":           nil,
	"zigpoll.list_responses":       nil,
	"zigpoll.list_slides":          nil,
}

var zigpollRoutes = map[string]ZigpollRoute{
	"zigpoll.generate_survey_link": {
		Method: "POST",
		Path:   "/generate-survey-link",
		Body:   []string{"pollId", "metadata", "expiresAt"},
	},
	"zigpoll.get_current_user": {
		Method: "GET",
		Path:   "/me",
	},
	"zigpoll.get_poll": {
		Method: "GET",
		Path:   "/poll",
		Query:  []string{"pollId"},
	},
	"zigpoll.list_accounts": {
		Method: "GET",
		Path:   "/accounts",
	},
	"zigpoll.list_participants": {
		Method: "GET",
		Path:   "/participants",
		Query:  []string{"accountId", "pollId", "slideId", "startCursor", "limit"},
	},
	"zigpoll.list_polls": {
		Method: "GET",
		Path:   "/polls",
		Query:  []string{"accountId"},
	},
	"zigpoll.list_responses": {
		Method: "GET",
		Path:   "/responses",
		Query:  []string{"accountId", "pollId", "slideId", "startCursor", "limit", "createdAfter", "createdBefore"},
	},
	"zigpoll.list_slides": {
		Method: "GET",
		Path:   "/slides",
		Query:  []string{"pollId"},
	},
}

type ZigpollExecutor struct {
	client  *http.Client
	baseURL string
}

func NewZigpollExecutor() *ZigpollExecutor {
	return &ZigpollExecutor{client: http.DefaultClient, baseURL: zigpollAPIBaseURL}
}

func (e *ZigpollExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := zigpollRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "zigpoll", true)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range zigpollRequiredFields[req.ActionID] {
		if err := zigpollRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := zigpollRequireField(input, field); err != nil {
			return nil, err
		}
	}

	if req.ActionID == "zigpoll.list_participants" || req.ActionID == "zigpoll.list_responses" {
		count := 0
		for _, key := range []string{"accountId", "pollId", "slideId"} {
			if providers.ProviderStringOrEmpty(input[key]) != "" {
				count++
			}
		}
		if count != 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Provide exactly one of accountId, pollId, or slideId.")
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := zigpollPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := zigpollPathValue(input, key)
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
	headers := map[string]string{"accept": "application/json", "Authorization": "" + secret}

	body, err := zigpollBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "zigpoll"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "zigpoll"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func zigpollBuildBody(input map[string]any, route ZigpollRoute, secret string) (any, error) {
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

func zigpollRequireField(input map[string]any, name string) error {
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

func zigpollPathValue(input map[string]any, name string) (string, error) {
	if err := zigpollRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func zigpollStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
