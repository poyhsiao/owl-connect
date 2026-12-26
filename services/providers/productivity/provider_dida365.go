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

const dida365APIBaseURL = "https://api.dida365.com"

type Dida365Route struct {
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

var dida365RequiredFields = map[string][]string{
	"dida365.complete_task":                  nil,
	"dida365.create_or_update_habit_checkin": []string{"habitId", "stamp"},
	"dida365.create_project":                 []string{"name"},
	"dida365.create_task":                    []string{"projectId", "title"},
	"dida365.delete_project":                 nil,
	"dida365.delete_task":                    nil,
	"dida365.filter_tasks":                   nil,
	"dida365.get_habit":                      nil,
	"dida365.get_project_by_id":              nil,
	"dida365.get_project_with_data":          nil,
	"dida365.get_task_by_project_and_id":     nil,
	"dida365.get_user_project":               nil,
	"dida365.list_all_tasks":                 nil,
	"dida365.list_completed_tasks":           nil,
	"dida365.list_habit_checkins":            nil,
	"dida365.list_habits":                    nil,
	"dida365.move_tasks":                     nil,
	"dida365.update_project":                 []string{"projectId"},
	"dida365.update_task":                    []string{"projectId", "taskId"},
}

var dida365Routes = map[string]Dida365Route{
	"dida365.complete_task": {
		Method: "POST",
		Path:   "/open/v1/project/{projectId}/task/{taskId}/complete",
		PathMap: map[string]string{
			"{projectId}": "projectId",
			"{taskId}":    "taskId",
		},
		ExtraRequired: []string{"projectId", "taskId"},
	},
	"dida365.create_or_update_habit_checkin": {
		Method: "POST",
		Path:   "/open/v1/habit/{habitId}/checkin",
		PathMap: map[string]string{
			"{habitId}": "habitId",
		},
		Body: []string{"stamp", "time", "opTime", "value", "goal", "status"},
	},
	"dida365.create_project": {
		Method: "POST",
		Path:   "/open/v1/project",
		Body:   []string{"name", "color", "sortOrder", "viewMode", "kind"},
	},
	"dida365.create_task": {
		Method: "POST",
		Path:   "/open/v1/task",
		Body:   []string{"projectId", "title", "content", "desc", "isAllDay", "startDate", "dueDate", "timeZone", "reminders", "tags", "repeatFlag", "priority", "sortOrder", "items"},
	},
	"dida365.delete_project": {
		Method: "DELETE",
		Path:   "/open/v1/project/{projectId}",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
		ExtraRequired: []string{"projectId"},
	},
	"dida365.delete_task": {
		Method: "DELETE",
		Path:   "/open/v1/project/{projectId}/task/{taskId}",
		PathMap: map[string]string{
			"{projectId}": "projectId",
			"{taskId}":    "taskId",
		},
		ExtraRequired: []string{"projectId", "taskId"},
	},
	"dida365.filter_tasks": {
		Method: "POST",
		Path:   "/open/v1/task/filter",
		Body:   []string{"projectIds", "startDate", "endDate", "priority", "tag", "status"},
	},
	"dida365.get_habit": {
		Method: "GET",
		Path:   "/open/v1/habit/{habitId}",
		PathMap: map[string]string{
			"{habitId}": "habitId",
		},
		ExtraRequired: []string{"habitId"},
	},
	"dida365.get_project_by_id": {
		Method: "GET",
		Path:   "/open/v1/project/{projectId}",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
		ExtraRequired: []string{"projectId"},
	},
	"dida365.get_project_with_data": {
		Method: "GET",
		Path:   "/open/v1/project/{projectId}/data",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
		ExtraRequired: []string{"projectId"},
	},
	"dida365.get_task_by_project_and_id": {
		Method: "GET",
		Path:   "/open/v1/project/{projectId}/task/{taskId}",
		PathMap: map[string]string{
			"{projectId}": "projectId",
			"{taskId}":    "taskId",
		},
		ExtraRequired: []string{"projectId", "taskId"},
	},
	"dida365.get_user_project": {
		Method: "GET",
		Path:   "/open/v1/project",
	},
	"dida365.list_all_tasks": {
		Method:   "GET",
		Path:     "/open/v1/project",
		Query:    []string{"limit", "includeClosedProjects"},
		QueryCSV: []string{"projectIds"},
	},
	"dida365.list_completed_tasks": {
		Method: "POST",
		Path:   "/open/v1/task/completed",
		Body:   []string{"projectIds", "startDate", "endDate"},
	},
	"dida365.list_habit_checkins": {
		Method:        "GET",
		Path:          "/open/v1/habit/checkins",
		Query:         []string{"from", "to"},
		ExtraRequired: []string{"from", "to", "habitIds"},
		QueryCSV:      []string{"habitIds"},
	},
	"dida365.list_habits": {
		Method: "GET",
		Path:   "/open/v1/habit",
	},
	"dida365.move_tasks": {
		Method: "POST",
		Path:   "/open/v1/task/move",
		Body:   []string{"moves"},
	},
	"dida365.update_project": {
		Method: "POST",
		Path:   "/open/v1/project/{projectId}",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
		Body: []string{"name", "color", "sortOrder", "viewMode", "kind"},
	},
	"dida365.update_task": {
		Method: "POST",
		Path:   "/open/v1/task/{taskId}",
		PathMap: map[string]string{
			"{taskId}": "taskId",
		},
		Body:          []string{"id", "projectId", "title", "content", "desc", "isAllDay", "startDate", "dueDate", "timeZone", "reminders", "tags", "repeatFlag", "priority", "sortOrder", "items"},
		ExtraRequired: []string{"projectId", "taskId"},
	},
}

type Dida365Executor struct {
	client  *http.Client
	baseURL string
}

func NewDida365Executor() *Dida365Executor {
	return &Dida365Executor{client: http.DefaultClient, baseURL: dida365APIBaseURL}
}

func (e *Dida365Executor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := dida365Routes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, _, err := providers.ProviderOAuthCredential(req.Credentials, "Dida365")
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range dida365RequiredFields[req.ActionID] {
		if err := dida365RequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := dida365RequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := dida365PathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := dida365PathValue(input, key)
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

	body, err := dida365BuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(dida365StatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Dida365"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Dida365"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func dida365BuildBody(input map[string]any, route Dida365Route, secret string) (any, error) {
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

func dida365RequireField(input map[string]any, name string) error {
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

func dida365PathValue(input map[string]any, name string) (string, error) {
	if err := dida365RequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func dida365StatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
