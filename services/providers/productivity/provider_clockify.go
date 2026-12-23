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

const clockifyBaseURL = "https://api.clockify.me/api/v1"

type clockifyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewClockifyExecutor() *clockifyExecutor {
	return &clockifyExecutor{client: http.DefaultClient, baseURL: clockifyBaseURL}
}

func (e *clockifyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Clockify", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	call := func(method, path string, query url.Values, body map[string]any) (any, http.Header, error) {
		return e.request(ctx, auth.HeaderValue, secret, method, path, query, body)
	}
	object := func(method, path string, query url.Values, body map[string]any, label string) (map[string]any, error) {
		payload, _, err := call(method, path, query, body)
		if err != nil {
			return nil, err
		}
		return clockifyObject(payload, label)
	}

	switch req.ActionID {
	case "clockify.get_current_user":
		user, err := object(http.MethodGet, "/user", nil, nil, "clockify user response")
		if err != nil {
			return nil, err
		}
		return map[string]any{"user": user}, nil
	case "clockify.list_workspaces":
		payload, _, err := call(http.MethodGet, "/workspaces", clockifyQuery(req.Input, "roles"), nil)
		if err != nil {
			return nil, err
		}
		workspaces, err := clockifyArray(payload, "clockify workspace list response")
		if err != nil {
			return nil, err
		}
		return map[string]any{"workspaces": workspaces}, nil
	case "clockify.get_workspace":
		workspaceID, err := providers.ProviderInputString(req.Input, "workspaceId")
		if err != nil {
			return nil, err
		}
		workspace, err := object(http.MethodGet, "/workspaces/"+url.PathEscape(workspaceID), nil, nil, "clockify workspace response")
		if err != nil {
			return nil, err
		}
		return map[string]any{"workspace": workspace}, nil
	case "clockify.list_projects":
		workspaceID, err := providers.ProviderInputString(req.Input, "workspaceId")
		if err != nil {
			return nil, err
		}
		query := clockifyQuery(req.Input, "name", "page", "users", "clients", "archived", "billable", "hydrated",
			"page-size", "sort-order", "is-template", "sort-column", "user-status", "client-status", "contains-users", "contains-client")
		payload, header, err := call(http.MethodGet, "/workspaces/"+url.PathEscape(workspaceID)+"/projects", query, nil)
		if err != nil {
			return nil, err
		}
		projects, err := clockifyArray(payload, "clockify project list response")
		if err != nil {
			return nil, err
		}
		return map[string]any{"projects": projects, "pagination": clockifyPagination(req.Input, header)}, nil
	case "clockify.get_project":
		workspaceID, projectID, err := clockifyProjectPath(req.Input)
		if err != nil {
			return nil, err
		}
		project, err := object(http.MethodGet, "/workspaces/"+url.PathEscape(workspaceID)+"/projects/"+url.PathEscape(projectID), clockifyQuery(req.Input, "hydrated"), nil, "clockify project response")
		if err != nil {
			return nil, err
		}
		return map[string]any{"project": project}, nil
	case "clockify.create_project":
		workspaceID, err := providers.ProviderInputString(req.Input, "workspaceId")
		if err != nil {
			return nil, err
		}
		project, err := object(http.MethodPost, "/workspaces/"+url.PathEscape(workspaceID)+"/projects", nil, clockifyProjectBody(req.Input), "clockify project creation response")
		if err != nil {
			return nil, err
		}
		return map[string]any{"project": project}, nil
	case "clockify.update_project":
		workspaceID, projectID, err := clockifyProjectPath(req.Input)
		if err != nil {
			return nil, err
		}
		fields := []string{"name", "note", "color", "isPublic", "archived", "billable", "clientId", "costRate", "hourlyRate"}
		if !clockifyHasAny(req.Input, fields) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "update_project requires at least one writable field.")
		}
		project, err := object(http.MethodPut, "/workspaces/"+url.PathEscape(workspaceID)+"/projects/"+url.PathEscape(projectID), nil, clockifyProjectBody(req.Input), "clockify project update response")
		if err != nil {
			return nil, err
		}
		return map[string]any{"project": project}, nil
	case "clockify.delete_project":
		workspaceID, projectID, err := clockifyProjectPath(req.Input)
		if err != nil {
			return nil, err
		}
		if _, _, err := call(http.MethodDelete, "/workspaces/"+url.PathEscape(workspaceID)+"/projects/"+url.PathEscape(projectID), nil, nil); err != nil {
			return nil, err
		}
		return map[string]any{"deleted": true}, nil
	case "clockify.list_tasks":
		workspaceID, projectID, err := clockifyProjectPath(req.Input)
		if err != nil {
			return nil, err
		}
		query := clockifyQuery(req.Input, "name", "page", "is-active", "page-size", "sort-order", "sort-column", "strict-name-search")
		payload, header, err := call(http.MethodGet, "/workspaces/"+url.PathEscape(workspaceID)+"/projects/"+url.PathEscape(projectID)+"/tasks", query, nil)
		if err != nil {
			return nil, err
		}
		tasks, err := clockifyArray(payload, "clockify task list response")
		if err != nil {
			return nil, err
		}
		return map[string]any{"tasks": tasks, "pagination": clockifyPagination(req.Input, header)}, nil
	case "clockify.create_task":
		workspaceID, projectID, err := clockifyProjectPath(req.Input)
		if err != nil {
			return nil, err
		}
		task, err := object(http.MethodPost, "/workspaces/"+url.PathEscape(workspaceID)+"/projects/"+url.PathEscape(projectID)+"/tasks", nil, clockifyTaskBody(req.Input), "clockify task creation response")
		if err != nil {
			return nil, err
		}
		return map[string]any{"task": task}, nil
	case "clockify.list_time_entries":
		workspaceID, userID, err := clockifyUserPath(req.Input)
		if err != nil {
			return nil, err
		}
		query := clockifyQuery(req.Input, "start", "end", "page", "tags", "task", "project", "hydrated", "page-size", "description", "in-progress")
		payload, header, err := call(http.MethodGet, "/workspaces/"+url.PathEscape(workspaceID)+"/user/"+url.PathEscape(userID)+"/time-entries", query, nil)
		if err != nil {
			return nil, err
		}
		entries, err := clockifyArray(payload, "clockify time entry list response")
		if err != nil {
			return nil, err
		}
		return map[string]any{"time_entries": entries, "pagination": clockifyPagination(req.Input, header)}, nil
	case "clockify.create_time_entry":
		workspaceID, userID, err := clockifyUserPath(req.Input)
		if err != nil {
			return nil, err
		}
		entry, err := object(http.MethodPost, "/workspaces/"+url.PathEscape(workspaceID)+"/user/"+url.PathEscape(userID)+"/time-entries", nil, clockifyTimeEntryBody(req.Input), "clockify time entry creation response")
		if err != nil {
			return nil, err
		}
		return map[string]any{"time_entry": entry}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *clockifyExecutor) request(ctx context.Context, apiKey, secret, method, path string, query url.Values, body map[string]any) (any, http.Header, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var requestBody any
	if body != nil {
		requestBody = body
	}
	var header http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:         method,
		URL:            target,
		Body:           requestBody,
		Headers:        map[string]string{"accept": "application/json", "x-api-key": apiKey},
		ResponseHeader: &header,
	})
	if err != nil {
		return nil, header, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, header, err
	}
	if status < 200 || status >= 300 {
		message := clockifyErrorMessage(payload)
		if message == "" {
			message = "Clockify request failed with status " + strconv.Itoa(status)
		}
		return nil, header, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}

	return payload, header, nil
}

func clockifyQuery(input map[string]any, keys ...string) url.Values {
	query := url.Values{}
	for _, key := range keys {
		value, ok := input[key]
		if !ok || value == nil || value == "" {
			continue
		}
		if items, ok := value.([]any); ok {
			for _, item := range items {
				query.Add(key, clockifyQueryValue(item))
			}
			continue
		}
		query.Set(key, clockifyQueryValue(value))
	}

	return query
}

func clockifyQueryValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case int:
		return strconv.Itoa(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return providers.ProviderStringValue(value)
	}
}

func clockifyPagination(input map[string]any, header http.Header) any {
	page, hasPage, _ := providers.ProviderOptionalInt(input, "page")
	pageSize, hasPageSize, _ := providers.ProviderOptionalInt(input, "page-size")
	lastPage, hasLastPage := false, false
	switch header.Get("last-page") {
	case "true":
		lastPage, hasLastPage = true, true
	case "false":
		lastPage, hasLastPage = false, true
	}
	if !hasPage && !hasPageSize && !hasLastPage {
		return nil
	}
	output := map[string]any{}
	if hasPage {
		output["page"] = page
	}
	if hasPageSize {
		output["page_size"] = pageSize
	}
	if hasLastPage {
		output["last_page"] = lastPage
	}

	return output
}

func clockifyProjectBody(input map[string]any) map[string]any {
	body := map[string]any{}
	if value := providers.ProviderOptionalString(input, "name"); value != "" {
		body["name"] = strings.TrimSpace(value)
	}
	if value, ok := input["note"].(string); ok {
		body["note"] = value
	}
	if value := providers.ProviderOptionalString(input, "color"); value != "" {
		body["color"] = strings.TrimSpace(value)
	}
	for _, field := range []string{"billable", "archived", "isPublic"} {
		if value, ok := input[field].(bool); ok {
			body[field] = value
		}
	}
	if value := providers.ProviderOptionalString(input, "clientId"); value != "" {
		body["clientId"] = strings.TrimSpace(value)
	}
	for _, field := range []string{"estimate", "costRate", "hourlyRate"} {
		if value, ok := input[field].(map[string]any); ok {
			body[field] = value
		}
	}

	return body
}

func clockifyTaskBody(input map[string]any) map[string]any {
	body := map[string]any{}
	if value := providers.ProviderOptionalString(input, "name"); value != "" {
		body["name"] = strings.TrimSpace(value)
	}
	for _, field := range []string{"status", "estimate"} {
		if value := providers.ProviderOptionalString(input, field); value != "" {
			body[field] = strings.TrimSpace(value)
		}
	}
	if value, ok := input["billable"].(bool); ok {
		body["billable"] = value
	}
	if value, ok := input["assigneeIds"].([]any); ok {
		body["assigneeIds"] = value
	}

	return body
}

func clockifyTimeEntryBody(input map[string]any) map[string]any {
	body := map[string]any{}
	for _, field := range []string{"start", "end", "projectId", "taskId"} {
		if value := providers.ProviderOptionalString(input, field); value != "" {
			body[field] = strings.TrimSpace(value)
		}
	}
	if value, ok := input["description"].(string); ok {
		body["description"] = value
	}
	if value, ok := input["billable"].(bool); ok {
		body["billable"] = value
	}
	for _, field := range []string{"tagIds", "customFieldValues"} {
		if value, ok := input[field].([]any); ok {
			body[field] = value
		}
	}

	return body
}

func clockifyHasAny(input map[string]any, fields []string) bool {
	for _, field := range fields {
		if _, ok := input[field]; ok {
			return true
		}
	}

	return false
}

func clockifyProjectPath(input map[string]any) (string, string, error) {
	workspaceID, err := providers.ProviderInputString(input, "workspaceId")
	if err != nil {
		return "", "", err
	}
	projectID, err := providers.ProviderInputString(input, "projectId")
	if err != nil {
		return "", "", err
	}

	return workspaceID, projectID, nil
}

func clockifyUserPath(input map[string]any) (string, string, error) {
	workspaceID, err := providers.ProviderInputString(input, "workspaceId")
	if err != nil {
		return "", "", err
	}
	userID, err := providers.ProviderInputString(input, "userId")
	if err != nil {
		return "", "", err
	}

	return workspaceID, userID, nil
}

func clockifyObject(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s was not a JSON object.", label)
	}

	return record, nil
}

func clockifyArray(payload any, label string) ([]any, error) {
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s was not a JSON array.", label)
	}

	return items, nil
}

func clockifyErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"message", "error", "title"} {
		if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	if nested, ok := record["error"].(map[string]any); ok {
		for _, field := range []string{"message", "details"} {
			if text, ok := nested[field].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	if code, ok := record["code"].(string); ok && strings.TrimSpace(code) != "" {
		return strings.TrimSpace(code)
	}

	return ""
}
