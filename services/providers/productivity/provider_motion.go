package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const motionAPIBaseURL = "https://api.usemotion.com/v1"

var (
	motionActionNames = map[string]bool{
		"motion.create_project":  true,
		"motion.create_task":     true,
		"motion.delete_task":     true,
		"motion.get_my_user":     true,
		"motion.get_project":     true,
		"motion.get_task":        true,
		"motion.list_projects":   true,
		"motion.list_schedules":  true,
		"motion.list_statuses":   true,
		"motion.list_tasks":      true,
		"motion.list_users":      true,
		"motion.list_workspaces": true,
		"motion.update_task":     true,
	}
	motionTaskUpdateFields = map[string]bool{
		"name": true, "workspaceId": true, "dueDate": true, "duration": true, "status": true,
		"autoScheduled": true, "projectId": true, "description": true, "priority": true,
		"labels": true, "assigneeId": true,
	}
)

type motionExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMotionExecutor() *motionExecutor {
	return &motionExecutor{client: http.DefaultClient, baseURL: motionAPIBaseURL}
}

func (e *motionExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !motionActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Motion", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	method, path := http.MethodGet, ""
	query := url.Values{}
	var body map[string]any
	switch req.ActionID {
	case "motion.list_workspaces":
		path = "/workspaces"
	case "motion.list_users":
		path = "/users"
		setOptionalQuery(query, req.Input, "workspaceId")
	case "motion.get_my_user":
		path = "/users/me"
	case "motion.list_projects":
		path = "/projects"
		workspaceID, err := providers.ProviderInputString(req.Input, "workspaceId")
		if err != nil {
			return nil, err
		}
		query.Set("workspaceId", workspaceID)
		setOptionalQuery(query, req.Input, "cursor")
	case "motion.get_project", "motion.get_task":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		if req.ActionID == "motion.get_project" {
			path = "/projects/" + providers.JSEncode(id)
		} else {
			path = "/tasks/" + providers.JSEncode(id)
		}
	case "motion.create_project":
		method, path, body = http.MethodPost, "/projects", motionBody(req.Input, nil)
	case "motion.create_task":
		method, path, body = http.MethodPost, "/tasks", motionBody(req.Input, nil)
	case "motion.list_tasks":
		if req.Input["includeAllStatuses"] != nil && req.Input["status"] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "includeAllStatuses and status cannot be provided together.")
		}
		path = "/tasks"
		for _, key := range []string{"workspaceId", "projectId", "assigneeId", "cursor", "label", "name"} {
			setOptionalQuery(query, req.Input, key)
		}
		if all, ok := req.Input["includeAllStatuses"].(bool); ok {
			query.Set("includeAllStatuses", motionBoolString(all))
		}
		if status, ok := req.Input["status"].([]any); ok {
			parts := make([]string, 0, len(status))
			for _, item := range status {
				text, ok := item.(string)
				if !ok || strings.TrimSpace(text) == "" {
					return nil, contract.Errorf(contract.ErrInvalidInput, "status items must be non-empty strings.")
				}
				parts = append(parts, text)
			}
			query.Set("status", strings.Join(parts, ","))
		} else if req.Input["status"] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "status must be a string array.")
		}
	case "motion.update_task":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		body = motionBody(req.Input, map[string]bool{"id": true})
		hasUpdate := false
		for key := range body {
			if motionTaskUpdateFields[key] {
				hasUpdate = true
				break
			}
		}
		if !hasUpdate {
			return nil, contract.Errorf(contract.ErrInvalidInput, "At least one task update field must be provided.")
		}
		method, path = http.MethodPatch, "/tasks/"+providers.JSEncode(id)
	case "motion.delete_task":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/tasks/"+providers.JSEncode(id)
	case "motion.list_statuses", "motion.list_schedules":
		workspaceID, err := providers.ProviderInputString(req.Input, "workspaceId")
		if err != nil {
			return nil, err
		}
		query.Set("workspaceId", workspaceID)
		if req.ActionID == "motion.list_statuses" {
			path = "/statuses"
		} else {
			path = "/schedules"
		}
	}

	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := motionErrorMessage(payload, status)
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret)), secret)
	}

	return motionResult(req.ActionID, payload)
}

func motionResult(action string, payload any) (any, error) {
	switch action {
	case "motion.list_workspaces":
		return map[string]any{"workspaces": motionArray(payload, "workspaces")}, nil
	case "motion.list_users":
		return map[string]any{"users": motionArray(payload, "users")}, nil
	case "motion.get_my_user":
		return map[string]any{"user": motionObject(payload)}, nil
	case "motion.list_projects", "motion.list_tasks":
		object := motionObject(payload)
		key := "projects"
		if action == "motion.list_tasks" {
			key = "tasks"
		}
		return map[string]any{"meta": motionObject(object["meta"]), key: motionArray(payload, key)}, nil
	case "motion.get_project", "motion.create_project":
		return map[string]any{"project": motionObject(payload)}, nil
	case "motion.get_task", "motion.create_task", "motion.update_task":
		return map[string]any{"task": motionObject(payload)}, nil
	case "motion.delete_task":
		return map[string]any{"deleted": true}, nil
	case "motion.list_statuses":
		return map[string]any{"statuses": motionArray(payload, "statuses")}, nil
	case "motion.list_schedules":
		return map[string]any{"schedules": motionArray(payload, "schedules")}, nil
	}

	return payload, nil
}

func motionBody(input map[string]any, skip map[string]bool) map[string]any {
	body := map[string]any{}
	for key, value := range input {
		if value == nil || skip[key] {
			continue
		}
		body[key] = value
	}

	return body
}

func motionObject(value any) map[string]any {
	object, _ := value.(map[string]any)
	if object == nil {
		return map[string]any{}
	}

	return object
}

func motionArray(payload any, key string) []any {
	if list, ok := payload.([]any); ok {
		return list
	}
	list, _ := motionObject(payload)[key].([]any)
	if list == nil {
		return []any{}
	}

	return list
}

func motionErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if object, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error", "detail", "title"} {
			if message := providers.ProviderOptionalString(object, key); message != "" {
				return message
			}
		}
	}

	return "Motion request failed with status " + strconv.Itoa(status)
}

func setOptionalQuery(query url.Values, input map[string]any, key string) {
	if value := providers.ProviderOptionalString(input, key); value != "" {
		query.Set(key, value)
	}
}

func motionBoolString(v bool) string {
	if v {
		return "true"
	}

	return "false"
}
