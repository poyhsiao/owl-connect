package social

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const typefullyAPIBaseURL = "https://api.typefully.com"

type TypefullyRoute struct {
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

var typefullyRequiredFields = map[string][]string{
	"typefully.create_draft":     nil,
	"typefully.delete_draft":     nil,
	"typefully.get_current_user": nil,
	"typefully.get_draft":        []string{"social_set_id", "draft_id"},
	"typefully.get_social_set":   nil,
	"typefully.list_drafts":      []string{"social_set_id"},
	"typefully.list_social_sets": nil,
	"typefully.update_draft":     []string{"social_set_id", "draft_id", "body"},
}

var typefullyRoutes = map[string]TypefullyRoute{
	"typefully.create_draft": {
		Method:     "POST",
		Path:       "/v2/social-sets/{social_set_id}/drafts",
		PathKeys:   []string{"social_set_id"},
		BodyObject: "body",
	},
	"typefully.delete_draft": {
		Method:   "DELETE",
		Path:     "/v2/social-sets/{social_set_id}/drafts/{draft_id}",
		PathKeys: []string{"social_set_id", "draft_id"},
	},
	"typefully.get_current_user": {
		Method: "GET",
		Path:   "/v2/me",
	},
	"typefully.get_draft": {
		Method:   "GET",
		Path:     "/v2/social-sets/{social_set_id}/drafts/{draft_id}",
		PathKeys: []string{"social_set_id", "draft_id"},
		Query:    []string{"exclude_comment_markers"},
	},
	"typefully.get_social_set": {
		Method:   "GET",
		Path:     "/v2/social-sets/{social_set_id}/",
		PathKeys: []string{"social_set_id"},
	},
	"typefully.list_drafts": {
		Method:   "GET",
		Path:     "/v2/social-sets/{social_set_id}/drafts",
		PathKeys: []string{"social_set_id"},
		Query:    []string{"limit", "offset", "status", "platform", "from_date", "to_date"},
	},
	"typefully.list_social_sets": {
		Method: "GET",
		Path:   "/v2/social-sets",
		Query:  []string{"limit", "offset"},
	},
	"typefully.update_draft": {
		Method:     "PATCH",
		Path:       "/v2/social-sets/{social_set_id}/drafts/{draft_id}",
		PathKeys:   []string{"social_set_id", "draft_id"},
		Query:      []string{"exclude_comment_markers"},
		BodyObject: "body",
	},
}

type TypefullyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTypefullyExecutor() *TypefullyExecutor {
	return &TypefullyExecutor{client: http.DefaultClient, baseURL: typefullyAPIBaseURL}
}

func (e *TypefullyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := typefullyRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "typefully", true)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range typefullyRequiredFields[req.ActionID] {
		if err := typefullyRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := typefullyRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := typefullyPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := typefullyPathValue(input, key)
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

	body, err := typefullyBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(typefullyStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "typefully"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "typefully"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func typefullyBuildBody(input map[string]any, route TypefullyRoute, secret string) (any, error) {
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

func typefullyRequireField(input map[string]any, name string) error {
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

func typefullyPathValue(input map[string]any, name string) (string, error) {
	if err := typefullyRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func typefullyStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
