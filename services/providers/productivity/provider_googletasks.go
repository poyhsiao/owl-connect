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

const googletasksAPIBaseURL = "https://tasks.googleapis.com/tasks/v1"

type GoogletasksRoute struct {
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

var googletasksRequiredFields = map[string][]string{
	"googletasks.clear_tasks":      []string{"tasklistId"},
	"googletasks.create_task_list": []string{"title"},
	"googletasks.delete_task":      []string{"tasklistId", "taskId"},
	"googletasks.delete_task_list": []string{"tasklistId"},
	"googletasks.get_task":         []string{"tasklistId", "taskId"},
	"googletasks.get_task_list":    []string{"tasklistId"},
	"googletasks.insert_task":      []string{"tasklistId"},
	"googletasks.list_all_tasks":   nil,
	"googletasks.list_task_lists":  nil,
	"googletasks.list_tasks":       []string{"tasklistId"},
	"googletasks.move_task":        []string{"tasklist", "task"},
	"googletasks.patch_task":       []string{"tasklistId", "taskId"},
	"googletasks.patch_task_list":  []string{"tasklistId", "title"},
	"googletasks.update_task":      []string{"tasklistId", "taskId", "id", "title"},
	"googletasks.update_task_full": []string{"tasklistId", "taskId", "id", "title"},
	"googletasks.update_task_list": []string{"tasklistId", "title"},
}

var googletasksRoutes = map[string]GoogletasksRoute{
	"googletasks.clear_tasks": {
		Method: "POST",
		Path:   "/lists/{tasklistId}/clear",
		PathMap: map[string]string{
			"{tasklistId}": "tasklistId",
		},
	},
	"googletasks.create_task_list": {
		Method: "POST",
		Path:   "/users/@me/lists",
		Body:   []string{"title"},
	},
	"googletasks.delete_task": {
		Method: "DELETE",
		Path:   "/lists/{tasklistId}/tasks/{taskId}",
		PathMap: map[string]string{
			"{taskId}":     "taskId",
			"{tasklistId}": "tasklistId",
		},
	},
	"googletasks.delete_task_list": {
		Method: "DELETE",
		Path:   "/users/@me/lists/{tasklistId}",
		PathMap: map[string]string{
			"{tasklistId}": "tasklistId",
		},
	},
	"googletasks.get_task": {
		Method: "GET",
		Path:   "/lists/{tasklistId}/tasks/{taskId}",
		PathMap: map[string]string{
			"{taskId}":     "taskId",
			"{tasklistId}": "tasklistId",
		},
	},
	"googletasks.get_task_list": {
		Method: "GET",
		Path:   "/users/@me/lists/{tasklistId}",
		PathMap: map[string]string{
			"{tasklistId}": "tasklistId",
		},
	},
	"googletasks.insert_task": {
		Method: "POST",
		Path:   "/lists/{tasklistId}/tasks",
		PathMap: map[string]string{
			"{tasklistId}": "tasklistId",
		},
		Body: []string{"id", "etag", "title", "notes", "status", "due", "completed", "deleted", "taskParent", "taskPrevious"},
	},
	"googletasks.list_all_tasks": {
		Method: "GET",
		Path:   "/users/@me/lists",
	},
	"googletasks.list_task_lists": {
		Method: "GET",
		Path:   "/users/@me/lists",
	},
	"googletasks.list_tasks": {
		Method: "GET",
		Path:   "/lists/{tasklistId}/tasks",
		PathMap: map[string]string{
			"{tasklistId}": "tasklistId",
		},
	},
	"googletasks.move_task": {
		Method: "POST",
		Path:   "/lists/{tasklist}/tasks/{task}/move",
		PathMap: map[string]string{
			"{tasklist}": "tasklist",
			"{task}":     "task",
		},
		Body: []string{"parent", "previous", "destinationTasklist"},
	},
	"googletasks.patch_task": {
		Method: "PATCH",
		Path:   "/lists/{tasklistId}/tasks/{taskId}",
		PathMap: map[string]string{
			"{taskId}":     "taskId",
			"{tasklistId}": "tasklistId",
		},
		Body: []string{"id", "etag", "title", "notes", "status", "due", "completed", "deleted"},
	},
	"googletasks.patch_task_list": {
		Method: "PATCH",
		Path:   "/users/@me/lists/{tasklistId}",
		PathMap: map[string]string{
			"{tasklistId}": "tasklistId",
		},
		Body: []string{"title"},
	},
	"googletasks.update_task": {
		Method: "PATCH",
		Path:   "/lists/{tasklistId}/tasks/{taskId}",
		PathMap: map[string]string{
			"{taskId}":     "taskId",
			"{tasklistId}": "tasklistId",
		},
		Body: []string{"id", "etag", "title", "notes", "status", "due", "completed", "deleted"},
	},
	"googletasks.update_task_full": {
		Method: "PUT",
		Path:   "/lists/{tasklistId}/tasks/{taskId}",
		PathMap: map[string]string{
			"{taskId}":     "taskId",
			"{tasklistId}": "tasklistId",
		},
		Body: []string{"id", "etag", "title", "notes", "status", "due", "completed", "deleted"},
	},
	"googletasks.update_task_list": {
		Method: "PUT",
		Path:   "/users/@me/lists/{tasklistId}",
		PathMap: map[string]string{
			"{tasklistId}": "tasklistId",
		},
		Body: []string{"title"},
	},
}

type GoogletasksExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGoogletasksExecutor() *GoogletasksExecutor {
	return &GoogletasksExecutor{client: http.DefaultClient, baseURL: googletasksAPIBaseURL}
}

func (e *GoogletasksExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := googletasksRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Google Tasks")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := ""
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Google Tasks", providers.OAuth2TokenExchange{
		URL: tokenEndpoint,
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range googletasksRequiredFields[req.ActionID] {
		if err := googletasksRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := googletasksRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := googletasksPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := googletasksPathValue(input, key)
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
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + token}

	body, err := googletasksBuildBody(input, route)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Google Tasks"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Google Tasks"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Google Tasks"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func googletasksBuildBody(input map[string]any, route GoogletasksRoute) (any, error) {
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

func googletasksRequireField(input map[string]any, name string) error {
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

func googletasksPathValue(input map[string]any, name string) (string, error) {
	if err := googletasksRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
