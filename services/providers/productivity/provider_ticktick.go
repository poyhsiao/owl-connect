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

const ticktickAPIBaseURL = "https://api.ticktick.com"

type TickTickRoute struct {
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

var ticktickRequiredFields = map[string][]string{
	"ticktick.batch_add_tasks":                nil,
	"ticktick.complete_task":                  nil,
	"ticktick.create_or_update_habit_checkin": []string{"habitId", "stamp"},
	"ticktick.create_project":                 []string{"name"},
	"ticktick.create_task":                    []string{"projectId", "title"},
	"ticktick.create_task2":                   []string{"projectId", "title"},
	"ticktick.delete_project":                 nil,
	"ticktick.delete_task":                    nil,
	"ticktick.filter_tasks":                   nil,
	"ticktick.get_habit":                      nil,
	"ticktick.get_project_by_id":              nil,
	"ticktick.get_project_with_data":          nil,
	"ticktick.get_task_by_project_and_id":     nil,
	"ticktick.get_user_project":               nil,
	"ticktick.list_all_tasks":                 nil,
	"ticktick.list_completed_tasks":           nil,
	"ticktick.list_habit_checkins":            nil,
	"ticktick.list_habits":                    nil,
	"ticktick.move_tasks":                     nil,
	"ticktick.update_project":                 []string{"projectId"},
	"ticktick.update_task":                    []string{"taskId", "projectId"},
}

var ticktickRoutes = map[string]TickTickRoute{
	"ticktick.batch_add_tasks": {
		Method: "POST",
		Path:   "/open/v1/task/batch",
	},
	"ticktick.complete_task": {
		Method: "POST",
		Path:   "/open/v1/project/{projectId}/task/{taskId}/complete",
		PathMap: map[string]string{
			"{projectId}": "projectId",
			"{taskId}":    "taskId",
		},
	},
	"ticktick.create_or_update_habit_checkin": {
		Method: "POST",
		Path:   "/open/v1/habit/{habitId}/checkin",
		PathMap: map[string]string{
			"{habitId}": "habitId",
		},
	},
	"ticktick.create_project": {
		Method: "POST",
		Path:   "/open/v1/project",
	},
	"ticktick.create_task": {
		Method: "POST",
		Path:   "/open/v1/task",
	},
	"ticktick.create_task2": {
		Method: "POST",
		Path:   "/create-task2",
		Body:   []string{"projectId", "title", "content", "desc", "isAllDay", "startDate", "dueDate", "timeZone", "reminders", "repeatFlag", "priority", "sortOrder", "items", "tags"},
	},
	"ticktick.delete_project": {
		Method: "DELETE",
		Path:   "/open/v1/project/{projectId}",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
	},
	"ticktick.delete_task": {
		Method: "DELETE",
		Path:   "/open/v1/project/{projectId}/task/{taskId}",
		PathMap: map[string]string{
			"{projectId}": "projectId",
			"{taskId}":    "taskId",
		},
	},
	"ticktick.filter_tasks": {
		Method: "POST",
		Path:   "/open/v1/task/filter",
	},
	"ticktick.get_habit": {
		Method: "POST",
		Path:   "/open/v1/habit/{habitId}",
		PathMap: map[string]string{
			"{habitId}": "habitId",
		},
	},
	"ticktick.get_project_by_id": {
		Method: "GET",
		Path:   "/get-project-by-id",
	},
	"ticktick.get_project_with_data": {
		Method: "GET",
		Path:   "/get-project-with-data",
	},
	"ticktick.get_task_by_project_and_id": {
		Method: "GET",
		Path:   "/get-task-by-project-and-id",
	},
	"ticktick.get_user_project": {
		Method: "GET",
		Path:   "/get-user-project",
	},
	"ticktick.list_all_tasks": {
		Method: "GET",
		Path:   "/list-all-tasks",
		Query:  []string{"limit"},
	},
	"ticktick.list_completed_tasks": {
		Method: "POST",
		Path:   "/open/v1/task/completed",
	},
	"ticktick.list_habit_checkins": {
		Method: "GET",
		Path:   "/open/v1/habit/checkins",
		Query:  []string{"from", "to"},
	},
	"ticktick.list_habits": {
		Method: "GET",
		Path:   "/open/v1/habit",
	},
	"ticktick.move_tasks": {
		Method: "POST",
		Path:   "/open/v1/task/move",
	},
	"ticktick.update_project": {
		Method: "POST",
		Path:   "/open/v1/project/{projectId}",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
	},
	"ticktick.update_task": {
		Method: "POST",
		Path:   "/open/v1/task/{taskId}",
		PathMap: map[string]string{
			"{taskId}": "taskId",
		},
	},
}

type TickTickExecutor struct {
	client   *http.Client
	baseURL  string
	tokenURL string
}

func NewTickTickExecutor() *TickTickExecutor {
	return &TickTickExecutor{client: http.DefaultClient, baseURL: ticktickAPIBaseURL, tokenURL: "https://ticktick.com/oauth/token"}
}

func (e *TickTickExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := ticktickRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "TickTick")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := "https://ticktick.com/oauth/token"
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "TickTick", providers.OAuth2TokenExchange{
		URL: tokenEndpoint,
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range ticktickRequiredFields[req.ActionID] {
		if err := ticktickRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := ticktickRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := ticktickPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := ticktickPathValue(input, key)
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

	body, err := ticktickBuildBody(input, route)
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
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "TickTick"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "TickTick"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "TickTick"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func ticktickBuildBody(input map[string]any, route TickTickRoute) (any, error) {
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

func ticktickRequireField(input map[string]any, name string) error {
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

func ticktickPathValue(input map[string]any, name string) (string, error) {
	if err := ticktickRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
