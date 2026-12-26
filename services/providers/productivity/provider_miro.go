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

const miroAPIBaseURL = "https://api.miro.com"

type MiroRoute struct {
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

var miroRequiredFields = map[string][]string{
	"miro.create_board":       []string{"name"},
	"miro.create_connector":   []string{"boardId", "startItem", "endItem"},
	"miro.create_shape":       []string{"boardId"},
	"miro.create_sticky_note": []string{"boardId", "data"},
	"miro.create_text":        []string{"boardId", "data"},
	"miro.delete_connector":   nil,
	"miro.delete_item":        nil,
	"miro.get_board":          nil,
	"miro.get_item":           nil,
	"miro.list_boards":        nil,
	"miro.list_items":         []string{"boardId"},
	"miro.update_sticky_note": []string{"boardId", "itemId"},
}

var miroRoutes = map[string]MiroRoute{
	"miro.create_board": {
		Method: "POST",
		Path:   "/v2/boards",
		Body:   []string{"name", "description", "teamId", "projectId", "policy"},
	},
	"miro.create_connector": {
		Method: "POST",
		Path:   "/v2/boards/{boardId}/connectors",
		PathMap: map[string]string{
			"{boardId}": "boardId",
		},
		Body: []string{"startItem", "endItem", "shape", "captions", "style"},
	},
	"miro.create_shape": {
		Method: "POST",
		Path:   "/v2/boards/{boardId}/shapes",
		PathMap: map[string]string{
			"{boardId}": "boardId",
		},
		Body: []string{"data", "style", "position", "geometry", "parent"},
	},
	"miro.create_sticky_note": {
		Method: "POST",
		Path:   "/v2/boards/{boardId}/sticky_notes",
		PathMap: map[string]string{
			"{boardId}": "boardId",
		},
		Body: []string{"data", "style", "position", "geometry", "parent"},
	},
	"miro.create_text": {
		Method: "POST",
		Path:   "/v2/boards/{boardId}/texts",
		PathMap: map[string]string{
			"{boardId}": "boardId",
		},
		Body: []string{"data", "style", "position", "geometry", "parent"},
	},
	"miro.delete_connector": {
		Method: "DELETE",
		Path:   "/v2/boards/{boardId}/connectors/{connectorId}",
		PathMap: map[string]string{
			"{boardId}":     "boardId",
			"{connectorId}": "connectorId",
		},
	},
	"miro.delete_item": {
		Method: "DELETE",
		Path:   "/v2/boards/{boardId}/items/{itemId}",
		PathMap: map[string]string{
			"{boardId}": "boardId",
			"{itemId}":  "itemId",
		},
	},
	"miro.get_board": {
		Method: "GET",
		Path:   "/v2/boards/{boardId}",
		PathMap: map[string]string{
			"{boardId}": "boardId",
		},
	},
	"miro.get_item": {
		Method: "GET",
		Path:   "/v2/boards/{boardId}/items/{itemId}",
		PathMap: map[string]string{
			"{boardId}": "boardId",
			"{itemId}":  "itemId",
		},
	},
	"miro.list_boards": {
		Method: "GET",
		Path:   "/v2/boards",
		Query:  []string{"teamId", "projectId", "query", "owner", "limit", "offset", "sort"},
		QueryMap: map[string]string{
			"project_id": "projectId",
			"team_id":    "teamId",
		},
	},
	"miro.list_items": {
		Method: "GET",
		Path:   "/v2/boards/{boardId}/items",
		PathMap: map[string]string{
			"{boardId}": "boardId",
		},
		Query: []string{"limit", "cursor", "type"},
	},
	"miro.update_sticky_note": {
		Method: "PATCH",
		Path:   "/v2/boards/{boardId}/sticky_notes/{itemId}",
		PathMap: map[string]string{
			"{boardId}": "boardId",
			"{itemId}":  "itemId",
		},
		Body: []string{"data", "style", "position", "geometry", "parent"},
	},
}

type MiroExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMiroExecutor() *MiroExecutor {
	return &MiroExecutor{client: http.DefaultClient, baseURL: miroAPIBaseURL}
}

func (e *MiroExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := miroRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "Miro")
	if err != nil {
		return nil, err
	}
	_, _ = tokenType, oauthValues

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range miroRequiredFields[req.ActionID] {
		if err := miroRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := miroRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := miroPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := miroPathValue(input, key)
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
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret}

	body, err := miroBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(miroStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Miro"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Miro"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func miroBuildBody(input map[string]any, route MiroRoute, secret string) (any, error) {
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

func miroRequireField(input map[string]any, name string) error {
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

func miroPathValue(input map[string]any, name string) (string, error) {
	if err := miroRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func miroStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
