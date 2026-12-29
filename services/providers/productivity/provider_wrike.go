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

const wrikeAPIBaseURL = "https://www.wrike.com/api/v4"

type WrikeRoute struct {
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

var wrikeRequiredFields = map[string][]string{
	"wrike.create_folder": []string{"folderId", "title"},
	"wrike.create_task":   []string{"folderId", "title"},
	"wrike.get_folders":   []string{"folderIds"},
	"wrike.get_tasks":     []string{"taskIds"},
	"wrike.list_contacts": nil,
	"wrike.list_folders":  nil,
	"wrike.list_tasks":    nil,
}

var wrikeRoutes = map[string]WrikeRoute{
	"wrike.create_folder": {
		Method:   "POST",
		Path:     "/folders/{folderId}/folders",
		PathKeys: []string{"folderId"},
		Query:    []string{"title", "description", "shareds", "withInvitations", "fields"},
	},
	"wrike.create_task": {
		Method:   "POST",
		Path:     "/folders/{folderId}/tasks",
		PathKeys: []string{"folderId"},
		Query:    []string{"title", "description", "status", "importance", "responsibles", "parents", "superTasks", "followers", "follow", "fields"},
	},
	"wrike.get_folders": {
		Method: "GET",
		Path:   "/folders/{folderIds}",
		Query:  []string{"withInvitations", "plainTextCustomFields", "fields"},
	},
	"wrike.get_tasks": {
		Method: "GET",
		Path:   "/tasks/{taskIds}",
		Query:  []string{"withInvitations", "plainTextCustomFields", "fields"},
	},
	"wrike.list_contacts": {
		Method: "GET",
		Path:   "/contacts",
		Query:  []string{"me", "deleted", "active", "name", "emails", "types", "fields"},
	},
	"wrike.list_folders": {
		Method: "GET",
		Path:   "/folders",
		Query:  []string{"permalink", "descendants", "project", "deleted", "pageSize", "nextPageToken", "fields"},
	},
	"wrike.list_tasks": {
		Method: "GET",
		Path:   "/tasks",
		Query:  []string{"title", "status", "importance", "type", "limit", "sortField", "sortOrder", "nextPageToken", "authors", "responsibles", "fields"},
	},
}

type WrikeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWrikeExecutor() *WrikeExecutor {
	return &WrikeExecutor{client: http.DefaultClient, baseURL: wrikeAPIBaseURL}
}

func (e *WrikeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := wrikeRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "wrike", true)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range wrikeRequiredFields[req.ActionID] {
		if err := wrikeRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := wrikeRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path
	if req.ActionID == "wrike.get_folders" || req.ActionID == "wrike.get_tasks" {
		field := "folderIds"
		prefix := "/folders/"
		if req.ActionID == "wrike.get_tasks" {
			field = "taskIds"
			prefix = "/tasks/"
		}
		items, _, err := providers.ProviderStringList(input, field)
		if err != nil || len(items) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty array.", field)
		}
		parts := make([]string, 0, len(items))
		for _, item := range items {
			if item == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must not contain empty ids.", field)
			}
			parts = append(parts, providers.JSEncode(item))
		}
		path = prefix + strings.Join(parts, ",")
	}

	for _, key := range route.PathKeys {
		value, err := wrikePathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := wrikePathValue(input, key)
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

	for _, key := range []string{"shareds", "fields", "responsibles", "parents", "superTasks", "followers", "authors", "types", "emails"} {
		if value, ok := input[key]; ok && value != nil {
			switch value.(type) {
			case []any, map[string]any:
				encoded, err := json.Marshal(value)
				if err != nil {
					return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
				}
				query.Set(key, string(encoded))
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

	body, err := wrikeBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderJSONErrorMessage(raw, "errorDescription", "error", "message")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "wrike"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "wrike"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func wrikeBuildBody(input map[string]any, route WrikeRoute, secret string) (any, error) {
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

func wrikeRequireField(input map[string]any, name string) error {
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

func wrikePathValue(input map[string]any, name string) (string, error) {
	if err := wrikeRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func wrikeStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
