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

const microsofttodoAPIBaseURL = "https://graph.microsoft.com/v1.0"

type MicrosoftTodoRoute struct {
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

var microsofttodoRequiredFields = map[string][]string{
	"microsoft_todo.create_checklist_item": []string{"listId", "taskId", "displayName"},
	"microsoft_todo.create_task":           []string{"listId", "title"},
	"microsoft_todo.create_task_list":      []string{"displayName"},
	"microsoft_todo.delete_checklist_item": []string{"listId", "taskId", "checklistItemId"},
	"microsoft_todo.delete_task":           []string{"listId", "taskId"},
	"microsoft_todo.delete_task_list":      []string{"listId"},
	"microsoft_todo.get_task":              []string{"listId", "taskId"},
	"microsoft_todo.get_task_list":         []string{"listId"},
	"microsoft_todo.list_checklist_items":  []string{"listId", "taskId"},
	"microsoft_todo.list_task_lists":       nil,
	"microsoft_todo.list_tasks":            []string{"listId"},
	"microsoft_todo.update_checklist_item": []string{"listId", "taskId", "checklistItemId"},
	"microsoft_todo.update_task":           []string{"listId", "taskId"},
	"microsoft_todo.update_task_list":      []string{"listId", "displayName"},
}

var microsofttodoRoutes = map[string]MicrosoftTodoRoute{
	"microsoft_todo.create_checklist_item": {
		Method: "POST",
		Path:   "/me/todo/lists/{listId}/tasks/{taskId}/checklistItems",
		PathMap: map[string]string{
			"{listId}": "listId",
			"{taskId}": "taskId",
		},
		Body: []string{"displayName"},
	},
	"microsoft_todo.create_task": {
		Method: "POST",
		Path:   "/me/todo/lists/{listId}/tasks",
		PathMap: map[string]string{
			"{listId}": "listId",
		},
		Body: []string{"title", "body", "status", "importance", "categories", "dueDateTime", "startDateTime", "isReminderOn", "reminderDateTime", "recurrence"},
	},
	"microsoft_todo.create_task_list": {
		Method: "POST",
		Path:   "/me/todo/lists",
		Body:   []string{"displayName"},
	},
	"microsoft_todo.delete_checklist_item": {
		Method: "DELETE",
		Path:   "/me/todo/lists/{listId}/tasks/{taskId}/checklistItems/{checklistItemId}",
		PathMap: map[string]string{
			"{checklistItemId}": "checklistItemId",
			"{listId}":          "listId",
			"{taskId}":          "taskId",
		},
	},
	"microsoft_todo.delete_task": {
		Method: "DELETE",
		Path:   "/me/todo/lists/{listId}/tasks/{taskId}",
		PathMap: map[string]string{
			"{listId}": "listId",
			"{taskId}": "taskId",
		},
	},
	"microsoft_todo.delete_task_list": {
		Method: "DELETE",
		Path:   "/me/todo/lists/{listId}",
		PathMap: map[string]string{
			"{listId}": "listId",
		},
	},
	"microsoft_todo.get_task": {
		Method: "GET",
		Path:   "/me/todo/lists/{listId}/tasks/{taskId}",
		PathMap: map[string]string{
			"{listId}": "listId",
			"{taskId}": "taskId",
		},
	},
	"microsoft_todo.get_task_list": {
		Method: "GET",
		Path:   "/me/todo/lists/{listId}",
		PathMap: map[string]string{
			"{listId}": "listId",
		},
	},
	"microsoft_todo.list_checklist_items": {
		Method: "GET",
		Path:   "/me/todo/lists/{listId}/tasks/{taskId}/checklistItems",
		PathMap: map[string]string{
			"{listId}": "listId",
			"{taskId}": "taskId",
		},
	},
	"microsoft_todo.list_task_lists": {
		Method: "GET",
		Path:   "/me/todo/lists",
		Query:  []string{"top", "skip", "filter", "orderby"},
	},
	"microsoft_todo.list_tasks": {
		Method: "GET",
		Path:   "/me/todo/lists/{listId}/tasks",
		PathMap: map[string]string{
			"{listId}": "listId",
		},
		Query: []string{"top", "skip", "filter", "orderby"},
		QueryMap: map[string]string{
			"$expand": "expandChecklistItems",
		},
	},
	"microsoft_todo.update_checklist_item": {
		Method: "PATCH",
		Path:   "/me/todo/lists/{listId}/tasks/{taskId}/checklistItems/{checklistItemId}",
		PathMap: map[string]string{
			"{checklistItemId}": "checklistItemId",
			"{listId}":          "listId",
			"{taskId}":          "taskId",
		},
		Body: []string{"displayName", "isChecked"},
	},
	"microsoft_todo.update_task": {
		Method: "PATCH",
		Path:   "/me/todo/lists/{listId}/tasks/{taskId}",
		PathMap: map[string]string{
			"{listId}": "listId",
			"{taskId}": "taskId",
		},
		Body: []string{"title", "body", "status", "importance", "categories", "dueDateTime", "startDateTime", "completedDateTime", "isReminderOn", "reminderDateTime", "recurrence"},
	},
	"microsoft_todo.update_task_list": {
		Method: "PATCH",
		Path:   "/me/todo/lists/{listId}",
		PathMap: map[string]string{
			"{listId}": "listId",
		},
		Body: []string{"displayName"},
	},
}

type MicrosoftTodoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMicrosoftTodoExecutor() *MicrosoftTodoExecutor {
	return &MicrosoftTodoExecutor{client: http.DefaultClient, baseURL: microsofttodoAPIBaseURL}
}

func (e *MicrosoftTodoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := microsofttodoRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "Microsoft To Do")
	if err != nil {
		return nil, err
	}
	_, _ = tokenType, oauthValues

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range microsofttodoRequiredFields[req.ActionID] {
		if err := microsofttodoRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := microsofttodoRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := microsofttodoPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := microsofttodoPathValue(input, key)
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

	body, err := microsofttodoBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(microsofttodoStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Microsoft To Do"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Microsoft To Do"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func microsofttodoBuildBody(input map[string]any, route MicrosoftTodoRoute, secret string) (any, error) {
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

func microsofttodoRequireField(input map[string]any, name string) error {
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

func microsofttodoPathValue(input map[string]any, name string) (string, error) {
	if err := microsofttodoRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func microsofttodoStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
