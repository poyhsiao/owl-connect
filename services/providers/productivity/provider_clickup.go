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

const clickupAPIBaseURL = "https://api.clickup.com/api/v2"

type ClickupRoute struct {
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

var clickupRequiredFields = map[string][]string{
	"clickup.add_dependency":                       []string{"taskId"},
	"clickup.add_tag_to_task":                      []string{"taskId", "tagName"},
	"clickup.add_task_link":                        []string{"taskId", "linksToTaskId"},
	"clickup.add_task_to_list":                     []string{"listId", "taskId"},
	"clickup.create_checklist":                     []string{"taskId", "name"},
	"clickup.create_checklist_item":                []string{"checklistId", "name"},
	"clickup.create_folder":                        []string{"spaceId", "name"},
	"clickup.create_folderless_list":               []string{"spaceId", "name"},
	"clickup.create_list":                          []string{"folderId", "name"},
	"clickup.create_list_from_template":            []string{"folderId", "templateId", "name"},
	"clickup.create_space":                         []string{"workspaceId", "name", "multipleAssignees", "features"},
	"clickup.create_task":                          []string{"listId", "name"},
	"clickup.create_task_attachment":               []string{"taskId", "fileName"},
	"clickup.create_task_comment":                  []string{"taskId", "commentText", "notifyAll"},
	"clickup.create_task_from_template":            []string{"listId", "templateId", "name"},
	"clickup.create_threaded_comment":              []string{"commentId", "commentText", "notifyAll"},
	"clickup.delete_checklist":                     []string{"checklistId"},
	"clickup.delete_checklist_item":                []string{"checklistId", "checklistItemId"},
	"clickup.delete_comment":                       []string{"commentId"},
	"clickup.delete_dependency":                    []string{"taskId"},
	"clickup.delete_folder":                        []string{"folderId"},
	"clickup.delete_list":                          []string{"listId"},
	"clickup.delete_space":                         []string{"spaceId"},
	"clickup.delete_task":                          []string{"taskId"},
	"clickup.delete_task_link":                     []string{"taskId", "linksToTaskId"},
	"clickup.get_current_user":                     nil,
	"clickup.get_custom_task_types":                []string{"workspaceId"},
	"clickup.get_folder":                           []string{"folderId"},
	"clickup.get_folder_custom_fields":             []string{"folderId"},
	"clickup.get_folder_views":                     []string{"folderId"},
	"clickup.get_list":                             []string{"listId"},
	"clickup.get_list_custom_fields":               []string{"listId"},
	"clickup.get_list_members":                     []string{"listId"},
	"clickup.get_list_views":                       []string{"listId"},
	"clickup.get_space":                            []string{"spaceId"},
	"clickup.get_space_custom_fields":              []string{"spaceId"},
	"clickup.get_space_tags":                       []string{"spaceId"},
	"clickup.get_space_views":                      []string{"spaceId"},
	"clickup.get_task":                             []string{"taskId"},
	"clickup.get_task_comments":                    []string{"taskId"},
	"clickup.get_task_members":                     []string{"taskId"},
	"clickup.get_task_templates":                   []string{"workspaceId", "page"},
	"clickup.get_threaded_comments":                []string{"commentId"},
	"clickup.get_user":                             []string{"workspaceId", "userId"},
	"clickup.get_view":                             []string{"viewId"},
	"clickup.get_view_tasks":                       []string{"viewId"},
	"clickup.get_workspace_custom_fields":          []string{"workspaceId"},
	"clickup.get_workspace_everything_level_views": []string{"workspaceId"},
	"clickup.list_folderless_lists":                []string{"spaceId"},
	"clickup.list_folders":                         []string{"spaceId"},
	"clickup.list_list_tasks":                      []string{"listId"},
	"clickup.list_lists":                           []string{"folderId"},
	"clickup.list_spaces":                          []string{"workspaceId"},
	"clickup.list_workspace_tasks":                 []string{"workspaceId"},
	"clickup.list_workspace_users":                 []string{"workspaceId"},
	"clickup.list_workspaces":                      nil,
	"clickup.move_task_to_home_list":               []string{"workspaceId", "taskId", "listId"},
	"clickup.remove_custom_field_value":            []string{"taskId", "fieldId"},
	"clickup.remove_tag_from_task":                 []string{"taskId", "tagName"},
	"clickup.remove_task_from_list":                []string{"listId", "taskId"},
	"clickup.set_custom_field_value":               []string{"taskId", "fieldId", "value"},
	"clickup.update_checklist":                     []string{"checklistId"},
	"clickup.update_checklist_item":                []string{"checklistId", "checklistItemId"},
	"clickup.update_comment":                       []string{"commentId", "commentText"},
	"clickup.update_folder":                        []string{"folderId", "name"},
	"clickup.update_list":                          []string{"listId"},
	"clickup.update_space":                         []string{"spaceId"},
	"clickup.update_task":                          []string{"taskId"},
}

var clickupRoutes = map[string]ClickupRoute{
	"clickup.add_dependency": {
		Method:   "POST",
		Path:     "/task/{taskId}/dependency",
		PathKeys: []string{"taskId"},
		Body:     []string{"dependsOnTaskId", "dependencyOfTaskId"},
	},
	"clickup.add_tag_to_task": {
		Method:   "POST",
		Path:     "/task/{taskId}/tag/{tagName}",
		PathKeys: []string{"taskId", "tagName"},
	},
	"clickup.add_task_link": {
		Method:   "POST",
		Path:     "/task/{taskId}/link/{linksToTaskId}",
		PathKeys: []string{"taskId", "linksToTaskId"},
	},
	"clickup.add_task_to_list": {
		Method:   "POST",
		Path:     "/list/{listId}/task/{taskId}",
		PathKeys: []string{"listId", "taskId"},
	},
	"clickup.create_checklist": {
		Method:   "POST",
		Path:     "/task/{taskId}/checklist",
		PathKeys: []string{"taskId"},
		Body:     []string{"name"},
	},
	"clickup.create_checklist_item": {
		Method:   "POST",
		Path:     "/checklist/{checklistId}/checklist_item",
		PathKeys: []string{"checklistId"},
		Body:     []string{"name", "assignee"},
	},
	"clickup.create_folder": {
		Method:   "POST",
		Path:     "/space/{spaceId}/folder",
		PathKeys: []string{"spaceId"},
		Body:     []string{"name"},
	},
	"clickup.create_folderless_list": {
		Method:   "POST",
		Path:     "/space/{spaceId}/list",
		PathKeys: []string{"spaceId"},
		Body:     []string{"name", "content", "markdownContent", "dueDate", "dueDateTime", "priority", "assignee", "status"},
	},
	"clickup.create_list": {
		Method:   "POST",
		Path:     "/folder/{folderId}/list",
		PathKeys: []string{"folderId"},
		Body:     []string{"name", "content", "markdownContent", "dueDate", "dueDateTime", "priority", "assignee", "status"},
	},
	"clickup.create_list_from_template": {
		Method:   "POST",
		Path:     "/folder/{folderId}/list_template/{templateId}",
		PathKeys: []string{"folderId", "templateId"},
		Body:     []string{"name", "options"},
	},
	"clickup.create_space": {
		Method:   "POST",
		Path:     "/team/{workspaceId}/space",
		PathKeys: []string{"workspaceId"},
		Body:     []string{"name", "multipleAssignees", "features"},
	},
	"clickup.create_task": {
		Method:   "POST",
		Path:     "/list/{listId}/task",
		PathKeys: []string{"listId"},
		Body:     []string{"name", "description", "markdownContent", "assigneeIds", "groupAssigneeIds", "tags", "status", "priority", "dueDate", "dueDateTime", "startDate", "startDateTime", "notifyAll", "parentTaskId", "linksToTaskId", "timeEstimate", "points", "customFields", "customItemId", "checkRequiredCustomFields"},
	},
	"clickup.create_task_attachment": {
		Method:   "POST",
		Path:     "/task/{taskId}/attachment",
		PathKeys: []string{"taskId"},
		Body:     []string{"fileName", "mimeType", "url", "contentText", "contentBase64"},
	},
	"clickup.create_task_comment": {
		Method:   "POST",
		Path:     "/task/{taskId}/comment",
		PathKeys: []string{"taskId"},
		Body:     []string{"commentText", "assignee", "groupAssignee", "notifyAll"},
	},
	"clickup.create_task_from_template": {
		Method:   "POST",
		Path:     "/list/{listId}/taskTemplate/{templateId}",
		PathKeys: []string{"listId", "templateId"},
		Body:     []string{"name"},
	},
	"clickup.create_threaded_comment": {
		Method:   "POST",
		Path:     "/comment/{commentId}/reply",
		PathKeys: []string{"commentId"},
		Body:     []string{"commentText", "assignee", "groupAssignee", "notifyAll"},
	},
	"clickup.delete_checklist": {
		Method:   "DELETE",
		Path:     "/checklist/{checklistId}",
		PathKeys: []string{"checklistId"},
	},
	"clickup.delete_checklist_item": {
		Method:   "DELETE",
		Path:     "/checklist/{checklistId}/checklist_item/{checklistItemId}",
		PathKeys: []string{"checklistId", "checklistItemId"},
	},
	"clickup.delete_comment": {
		Method:   "DELETE",
		Path:     "/comment/{commentId}",
		PathKeys: []string{"commentId"},
	},
	"clickup.delete_dependency": {
		Method:   "DELETE",
		Path:     "/task/{taskId}/dependency",
		PathKeys: []string{"taskId"},
	},
	"clickup.delete_folder": {
		Method:   "DELETE",
		Path:     "/folder/{folderId}",
		PathKeys: []string{"folderId"},
	},
	"clickup.delete_list": {
		Method:   "DELETE",
		Path:     "/list/{listId}",
		PathKeys: []string{"listId"},
	},
	"clickup.delete_space": {
		Method:   "DELETE",
		Path:     "/space/{spaceId}",
		PathKeys: []string{"spaceId"},
	},
	"clickup.delete_task": {
		Method:   "DELETE",
		Path:     "/task/{taskId}",
		PathKeys: []string{"taskId"},
	},
	"clickup.delete_task_link": {
		Method:   "DELETE",
		Path:     "/task/{taskId}/link/{linksToTaskId}",
		PathKeys: []string{"taskId", "linksToTaskId"},
	},
	"clickup.get_current_user": {
		Method: "GET",
		Path:   "/user",
	},
	"clickup.get_custom_task_types": {
		Method:   "GET",
		Path:     "/team/{workspaceId}/custom_item",
		PathKeys: []string{"workspaceId"},
	},
	"clickup.get_folder": {
		Method:   "GET",
		Path:     "/folder/{folderId}",
		PathKeys: []string{"folderId"},
	},
	"clickup.get_folder_custom_fields": {
		Method:   "GET",
		Path:     "/folder/{folderId}/field",
		PathKeys: []string{"folderId"},
	},
	"clickup.get_folder_views": {
		Method:   "GET",
		Path:     "/folder/{folderId}/view",
		PathKeys: []string{"folderId"},
	},
	"clickup.get_list": {
		Method:   "GET",
		Path:     "/list/{listId}",
		PathKeys: []string{"listId"},
	},
	"clickup.get_list_custom_fields": {
		Method:   "GET",
		Path:     "/list/{listId}/field",
		PathKeys: []string{"listId"},
	},
	"clickup.get_list_members": {
		Method:   "GET",
		Path:     "/list/{listId}/member",
		PathKeys: []string{"listId"},
	},
	"clickup.get_list_views": {
		Method:   "GET",
		Path:     "/list/{listId}/view",
		PathKeys: []string{"listId"},
	},
	"clickup.get_space": {
		Method:   "GET",
		Path:     "/space/{spaceId}",
		PathKeys: []string{"spaceId"},
	},
	"clickup.get_space_custom_fields": {
		Method:   "GET",
		Path:     "/space/{spaceId}/field",
		PathKeys: []string{"spaceId"},
	},
	"clickup.get_space_tags": {
		Method:   "GET",
		Path:     "/space/{spaceId}/tag",
		PathKeys: []string{"spaceId"},
	},
	"clickup.get_space_views": {
		Method:   "GET",
		Path:     "/space/{spaceId}/view",
		PathKeys: []string{"spaceId"},
	},
	"clickup.get_task": {
		Method:   "GET",
		Path:     "/task/{taskId}",
		PathKeys: []string{"taskId"},
		Query:    []string{"includeSubtasks", "includeMarkdownDescription"},
	},
	"clickup.get_task_comments": {
		Method:   "GET",
		Path:     "/task/{taskId}/comment",
		PathKeys: []string{"taskId"},
	},
	"clickup.get_task_members": {
		Method:   "GET",
		Path:     "/task/{taskId}/member",
		PathKeys: []string{"taskId"},
	},
	"clickup.get_task_templates": {
		Method:   "GET",
		Path:     "/team/{workspaceId}/taskTemplate",
		PathKeys: []string{"workspaceId"},
		Query:    []string{"page"},
	},
	"clickup.get_threaded_comments": {
		Method:   "GET",
		Path:     "/comment/{commentId}/reply",
		PathKeys: []string{"commentId"},
	},
	"clickup.get_user": {
		Method:   "GET",
		Path:     "/team/{workspaceId}/user/{userId}",
		PathKeys: []string{"workspaceId", "userId"},
		Query:    []string{"includeShared"},
	},
	"clickup.get_view": {
		Method:   "GET",
		Path:     "/view/{viewId}",
		PathKeys: []string{"viewId"},
	},
	"clickup.get_view_tasks": {
		Method:   "GET",
		Path:     "/view/{viewId}/task",
		PathKeys: []string{"viewId"},
		Query:    []string{"page"},
	},
	"clickup.get_workspace_custom_fields": {
		Method:   "GET",
		Path:     "/team/{workspaceId}/field",
		PathKeys: []string{"workspaceId"},
	},
	"clickup.get_workspace_everything_level_views": {
		Method:   "GET",
		Path:     "/team/{workspaceId}/view",
		PathKeys: []string{"workspaceId"},
	},
	"clickup.list_folderless_lists": {
		Method:   "GET",
		Path:     "/space/{spaceId}/list",
		PathKeys: []string{"spaceId"},
		Query:    []string{"archived"},
	},
	"clickup.list_folders": {
		Method:   "GET",
		Path:     "/space/{spaceId}/folder",
		PathKeys: []string{"spaceId"},
		Query:    []string{"archived"},
	},
	"clickup.list_list_tasks": {
		Method:   "GET",
		Path:     "/list/{listId}/task",
		PathKeys: []string{"listId"},
	},
	"clickup.list_lists": {
		Method:   "GET",
		Path:     "/folder/{folderId}/list",
		PathKeys: []string{"folderId"},
		Query:    []string{"archived"},
	},
	"clickup.list_spaces": {
		Method:   "GET",
		Path:     "/team/{workspaceId}/space",
		PathKeys: []string{"workspaceId"},
		Query:    []string{"archived"},
	},
	"clickup.list_workspace_tasks": {
		Method:   "GET",
		Path:     "/team/{workspaceId}/task",
		PathKeys: []string{"workspaceId"},
	},
	"clickup.list_workspace_users": {
		Method:   "GET",
		Path:     "/team/{workspaceId}/user",
		PathKeys: []string{"workspaceId"},
	},
	"clickup.list_workspaces": {
		Method: "GET",
		Path:   "/team",
	},
	"clickup.move_task_to_home_list": {
		Method:   "PUT",
		Path:     "/workspaces/{workspaceId}/tasks/{taskId}/home_list/{listId}",
		PathKeys: []string{"workspaceId", "taskId", "listId"},
		Body:     []string{"moveCustomFields", "customFieldsToMove", "statusMappings"},
	},
	"clickup.remove_custom_field_value": {
		Method:   "DELETE",
		Path:     "/task/{taskId}/field/{fieldId}",
		PathKeys: []string{"taskId", "fieldId"},
	},
	"clickup.remove_tag_from_task": {
		Method:   "DELETE",
		Path:     "/task/{taskId}/tag/{tagName}",
		PathKeys: []string{"taskId", "tagName"},
	},
	"clickup.remove_task_from_list": {
		Method:   "DELETE",
		Path:     "/list/{listId}/task/{taskId}",
		PathKeys: []string{"listId", "taskId"},
	},
	"clickup.set_custom_field_value": {
		Method:   "POST",
		Path:     "/task/{taskId}/field/{fieldId}",
		PathKeys: []string{"taskId", "fieldId"},
		Body:     []string{"value", "valueOptions"},
	},
	"clickup.update_checklist": {
		Method:   "PUT",
		Path:     "/checklist/{checklistId}",
		PathKeys: []string{"checklistId"},
		Body:     []string{"name", "position"},
	},
	"clickup.update_checklist_item": {
		Method:   "PUT",
		Path:     "/checklist/{checklistId}/checklist_item/{checklistItemId}",
		PathKeys: []string{"checklistId", "checklistItemId"},
		Body:     []string{"name", "assignee", "resolved", "parent"},
	},
	"clickup.update_comment": {
		Method:   "PUT",
		Path:     "/comment/{commentId}",
		PathKeys: []string{"commentId"},
		Body:     []string{"commentText", "assignee", "groupAssignee", "resolved"},
	},
	"clickup.update_folder": {
		Method:   "PUT",
		Path:     "/folder/{folderId}",
		PathKeys: []string{"folderId"},
		Body:     []string{"name"},
	},
	"clickup.update_list": {
		Method:   "PUT",
		Path:     "/list/{listId}",
		PathKeys: []string{"listId"},
		Body:     []string{"name", "content", "markdownContent", "dueDate", "dueDateTime", "priority", "assignee", "status", "unsetStatus"},
	},
	"clickup.update_space": {
		Method:   "PUT",
		Path:     "/space/{spaceId}",
		PathKeys: []string{"spaceId"},
		Body:     []string{"name", "color", "private", "adminCanManage", "multipleAssignees", "features"},
	},
	"clickup.update_task": {
		Method:   "PUT",
		Path:     "/task/{taskId}",
		PathKeys: []string{"taskId"},
		Body:     []string{"name", "description", "markdownContent", "status", "priority", "dueDate", "dueDateTime", "startDate", "startDateTime", "archived", "parentTaskId", "timeEstimate", "points", "assigneeIdsToAdd", "assigneeIdsToRemove", "customItemId"},
	},
}

type ClickupExecutor struct {
	client  *http.Client
	baseURL string
}

func NewClickupExecutor() *ClickupExecutor {
	return &ClickupExecutor{client: http.DefaultClient, baseURL: clickupAPIBaseURL}
}

func (e *ClickupExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := clickupRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "ClickUp")
	if err != nil {
		return nil, err
	}
	_, _ = tokenType, oauthValues

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range clickupRequiredFields[req.ActionID] {
		if err := clickupRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := clickupRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := clickupPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := clickupPathValue(input, key)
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

	target := strings.TrimRight(func() string {
		if strings.HasPrefix(path, "/workspaces/") {
			return "https://api.clickup.com/api/v3"
		}
		return e.baseURL
	}(), "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": clickupAuthorizationHeader(req.Credentials, secret, tokenType)}

	body, err := clickupBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(clickupStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "ClickUp"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "ClickUp"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func clickupBuildBody(input map[string]any, route ClickupRoute, secret string) (any, error) {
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

func clickupRequireField(input map[string]any, name string) error {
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

func clickupPathValue(input map[string]any, name string) (string, error) {
	if err := clickupRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func clickupStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
