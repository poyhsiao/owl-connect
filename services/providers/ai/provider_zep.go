package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const zepAPIBaseURL = "https://api.getzep.com/api/v2"

type ZepRoute struct {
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

var zepRequiredFields = map[string][]string{
	"zep.add_thread_messages": []string{"thread_id", "messages"},
	"zep.create_thread":       []string{"thread_id", "user_id"},
	"zep.create_user":         []string{"user_id"},
	"zep.delete_thread":       []string{"thread_id"},
	"zep.delete_user":         []string{"user_id"},
	"zep.get_project":         nil,
	"zep.get_thread_context":  []string{"thread_id"},
	"zep.get_thread_messages": []string{"thread_id"},
	"zep.get_user":            []string{"user_id"},
	"zep.list_threads":        nil,
	"zep.list_users":          nil,
	"zep.update_user":         []string{"user_id"},
}

var zepRoutes = map[string]ZepRoute{
	"zep.add_thread_messages": {
		Method:   "POST",
		Path:     "/threads/{thread_id}/messages",
		PathKeys: []string{"thread_id"},
		Body:     []string{"messages", "ignore_roles", "return_context", "strict_ontology"},
	},
	"zep.create_thread": {
		Method: "POST",
		Path:   "/threads",
		Body:   []string{"thread_id", "user_id"},
	},
	"zep.create_user": {
		Method: "POST",
		Path:   "/users",
		Body:   []string{"user_id", "email", "first_name", "last_name", "metadata", "time_zone", "disable_default_ontology"},
	},
	"zep.delete_thread": {
		Method:   "DELETE",
		Path:     "/threads/{thread_id}",
		PathKeys: []string{"thread_id"},
	},
	"zep.delete_user": {
		Method:   "DELETE",
		Path:     "/users/{user_id}",
		PathKeys: []string{"user_id"},
	},
	"zep.get_project": {
		Method: "GET",
		Path:   "/projects/info",
	},
	"zep.get_thread_context": {
		Method:   "GET",
		Path:     "/threads/{thread_id}/context",
		PathKeys: []string{"thread_id"},
		Query:    []string{"template_id"},
	},
	"zep.get_thread_messages": {
		Method:   "GET",
		Path:     "/threads/{thread_id}/messages",
		PathKeys: []string{"thread_id"},
		Query:    []string{"limit", "cursor", "lastn"},
	},
	"zep.get_user": {
		Method:   "GET",
		Path:     "/users/{user_id}",
		PathKeys: []string{"user_id"},
	},
	"zep.list_threads": {
		Method: "GET",
		Path:   "/threads",
		Query:  []string{"page_number", "page_size", "order_by", "asc"},
	},
	"zep.list_users": {
		Method: "GET",
		Path:   "/users-ordered",
		Query:  []string{"pageNumber", "pageSize", "search", "order_by", "asc"},
	},
	"zep.update_user": {
		Method:   "PATCH",
		Path:     "/users/{user_id}",
		PathKeys: []string{"user_id"},
		Body:     []string{"email", "first_name", "last_name", "metadata", "time_zone", "disable_default_ontology"},
	},
}

type ZepExecutor struct {
	client  *http.Client
	baseURL string
}

func NewZepExecutor() *ZepExecutor {
	return &ZepExecutor{client: http.DefaultClient, baseURL: zepAPIBaseURL}
}

func (e *ZepExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := zepRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "zep", true)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range zepRequiredFields[req.ActionID] {
		if err := zepRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := zepRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := zepPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := zepPathValue(input, key)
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
	headers := map[string]string{"accept": "application/json", "authorization": "Api-Key " + secret}

	body, err := zepBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "detail", "error")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "zep"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "zep"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func zepBuildBody(input map[string]any, route ZepRoute, secret string) (any, error) {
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

func zepRequireField(input map[string]any, name string) error {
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

func zepPathValue(input map[string]any, name string) (string, error) {
	if err := zepRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func zepStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
