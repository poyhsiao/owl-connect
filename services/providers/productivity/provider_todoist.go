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

const todoistAPIBaseURL = "https://api.todoist.com/api/v1"

type TodoistRoute struct {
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

var todoistRequiredFields = map[string][]string{
	"todoist.close_task":       nil,
	"todoist.create_comment":   []string{"content"},
	"todoist.create_project":   []string{"name"},
	"todoist.create_section":   []string{"projectId", "name"},
	"todoist.create_task":      []string{"content"},
	"todoist.get_comment":      nil,
	"todoist.get_current_user": nil,
	"todoist.get_project":      nil,
	"todoist.get_section":      nil,
	"todoist.get_task":         nil,
	"todoist.list_comments":    nil,
	"todoist.list_labels":      nil,
	"todoist.list_projects":    nil,
	"todoist.list_sections":    nil,
	"todoist.list_tasks":       nil,
	"todoist.update_comment":   nil,
	"todoist.update_project":   []string{"projectId"},
	"todoist.update_section":   []string{"sectionId"},
	"todoist.update_task":      []string{"taskId"},
}

var todoistRoutes = map[string]TodoistRoute{
	"todoist.close_task": {
		Method: "POST",
		Path:   "/tasks/{taskId}/close",
		PathMap: map[string]string{
			"{taskId}": "taskId",
		},
		ExtraRequired: []string{"taskId"},
	},
	"todoist.create_comment": {
		Method: "POST",
		Path:   "/comments",
		BodyMap: map[string]string{
			"attachment":     "attachment",
			"content":        "content",
			"project_id":     "projectId",
			"task_id":        "taskId",
			"uids_to_notify": "uidsToNotify",
		},
	},
	"todoist.create_project": {
		Method: "POST",
		Path:   "/projects",
		BodyMap: map[string]string{
			"color":        "color",
			"description":  "description",
			"is_favorite":  "isFavorite",
			"name":         "name",
			"parent_id":    "parentId",
			"view_style":   "viewStyle",
			"workspace_id": "workspaceId",
		},
	},
	"todoist.create_section": {
		Method: "POST",
		Path:   "/sections",
		BodyMap: map[string]string{
			"name":       "name",
			"order":      "order",
			"project_id": "projectId",
		},
	},
	"todoist.create_task": {
		Method: "POST",
		Path:   "/tasks",
		BodyMap: map[string]string{
			"assignee_id":   "assigneeId",
			"content":       "content",
			"description":   "description",
			"due_date":      "dueDate",
			"due_datetime":  "dueDatetime",
			"due_lang":      "dueLang",
			"due_string":    "dueString",
			"duration":      "duration",
			"duration_unit": "durationUnit",
			"labels":        "labels",
			"parent_id":     "parentId",
			"priority":      "priority",
			"project_id":    "projectId",
			"section_id":    "sectionId",
		},
	},
	"todoist.get_comment": {
		Method: "GET",
		Path:   "/comments/{commentId}",
		PathMap: map[string]string{
			"{commentId}": "commentId",
		},
		ExtraRequired: []string{"commentId"},
	},
	"todoist.get_current_user": {
		Method: "GET",
		Path:   "/user",
	},
	"todoist.get_project": {
		Method: "GET",
		Path:   "/projects/{projectId}",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
		ExtraRequired: []string{"projectId"},
	},
	"todoist.get_section": {
		Method: "GET",
		Path:   "/sections/{sectionId}",
		PathMap: map[string]string{
			"{sectionId}": "sectionId",
		},
		ExtraRequired: []string{"sectionId"},
	},
	"todoist.get_task": {
		Method: "GET",
		Path:   "/tasks/{taskId}",
		PathMap: map[string]string{
			"{taskId}": "taskId",
		},
		ExtraRequired: []string{"taskId"},
	},
	"todoist.list_comments": {
		Method: "GET",
		Path:   "/comments",
		QueryMap: map[string]string{
			"cursor":     "cursor",
			"limit":      "limit",
			"project_id": "projectId",
			"task_id":    "taskId",
		},
	},
	"todoist.list_labels": {
		Method: "GET",
		Path:   "/labels",
		QueryMap: map[string]string{
			"cursor": "cursor",
			"limit":  "limit",
		},
	},
	"todoist.list_projects": {
		Method: "GET",
		Path:   "/projects",
		QueryMap: map[string]string{
			"cursor":       "cursor",
			"folder_id":    "folderId",
			"limit":        "limit",
			"workspace_id": "workspaceId",
		},
	},
	"todoist.list_sections": {
		Method: "GET",
		Path:   "/sections",
		QueryMap: map[string]string{
			"cursor":     "cursor",
			"limit":      "limit",
			"project_id": "projectId",
		},
	},
	"todoist.list_tasks": {
		Method: "GET",
		Path:   "/tasks",
		QueryMap: map[string]string{
			"cursor":     "cursor",
			"goal_id":    "goalId",
			"ids":        "ids",
			"label":      "label",
			"limit":      "limit",
			"parent_id":  "parentId",
			"project_id": "projectId",
			"section_id": "sectionId",
		},
	},
	"todoist.update_comment": {
		Method: "POST",
		Path:   "/comments/{commentId}",
		PathMap: map[string]string{
			"{commentId}": "commentId",
		},
		Body:          []string{"content"},
		ExtraRequired: []string{"commentId", "content"},
	},
	"todoist.update_project": {
		Method: "POST",
		Path:   "/projects/{projectId}",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
		BodyMap: map[string]string{
			"child_order":  "childOrder",
			"color":        "color",
			"description":  "description",
			"folder_id":    "folderId",
			"is_collapsed": "isCollapsed",
			"is_favorite":  "isFavorite",
			"name":         "name",
			"view_style":   "viewStyle",
		},
		ExtraRequired: []string{"projectId"},
	},
	"todoist.update_section": {
		Method: "POST",
		Path:   "/sections/{sectionId}",
		PathMap: map[string]string{
			"{sectionId}": "sectionId",
		},
		BodyMap: map[string]string{
			"is_collapsed":  "isCollapsed",
			"name":          "name",
			"section_order": "sectionOrder",
		},
		ExtraRequired: []string{"sectionId"},
	},
	"todoist.update_task": {
		Method: "POST",
		Path:   "/tasks/{taskId}",
		PathMap: map[string]string{
			"{taskId}": "taskId",
		},
		BodyMap: map[string]string{
			"assignee_id":   "assigneeId",
			"content":       "content",
			"description":   "description",
			"due_date":      "dueDate",
			"due_datetime":  "dueDatetime",
			"due_lang":      "dueLang",
			"due_string":    "dueString",
			"duration":      "duration",
			"duration_unit": "durationUnit",
			"labels":        "labels",
			"parent_id":     "parentId",
			"priority":      "priority",
			"project_id":    "projectId",
			"section_id":    "sectionId",
		},
		ExtraRequired: []string{"taskId"},
	},
}

type TodoistExecutor struct {
	client   *http.Client
	baseURL  string
	tokenURL string
}

func NewTodoistExecutor() *TodoistExecutor {
	return &TodoistExecutor{client: http.DefaultClient, baseURL: todoistAPIBaseURL, tokenURL: "https://api.todoist.com/oauth/access_token"}
}

func (e *TodoistExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := todoistRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Todoist")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := "https://api.todoist.com/oauth/access_token"
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Todoist", providers.OAuth2TokenExchange{
		URL:        tokenEndpoint,
		AuthMethod: "form",
		GrantType:  "client_credentials",
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range todoistRequiredFields[req.ActionID] {
		if err := todoistRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := todoistRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := todoistPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := todoistPathValue(input, key)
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

	body, err := todoistBuildBody(input, route)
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
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Todoist"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Todoist"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Todoist"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func todoistBuildBody(input map[string]any, route TodoistRoute) (any, error) {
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

func todoistRequireField(input map[string]any, name string) error {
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

func todoistPathValue(input map[string]any, name string) (string, error) {
	if err := todoistRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
