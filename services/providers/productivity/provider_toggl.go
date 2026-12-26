package productivity

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const togglBaseURL = "https://api.track.toggl.com/api/v9"

type togglExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTogglExecutor() *togglExecutor {
	return &togglExecutor{client: http.DefaultClient, baseURL: togglBaseURL}
}

func (e *togglExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "Toggl Track",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyBasic(":api_token"),
		Headers: map[string]string{"accept": "application/json"},
		Message: func(payload any, status int) string {
			record, ok := payload.(map[string]any)
			if ok {
				for _, key := range []string{"message", "error", "title", "detail"} {
					if text, ok := record[key].(string); ok && text != "" {
						return text
					}
				}
				if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
					if first, ok := errors[0].(map[string]any); ok {
						if text, ok := first["message"].(string); ok && text != "" {
							return text
						}
					}
				}
			}
			return "toggl request failed with HTTP " + http.StatusText(status)
		},
		StatusError: func(status int, message string) error {
			if status == http.StatusTooManyRequests {
				return providers.ProviderStatusError(http.StatusTooManyRequests, message)
			}
			if status >= 400 && status < 500 {
				return contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}
			return providers.ProviderStatusError(http.StatusBadGateway, message)
		},
		Validate: func(action string, input map[string]any) error {
			switch action {
			case "toggl.get_workspace", "toggl.list_projects", "toggl.create_project",
				"toggl.list_tags", "toggl.create_tag", "toggl.create_time_entry":
				if err := togglPositiveInt(input, "workspaceId"); err != nil {
					return err
				}
			case "toggl.get_project", "toggl.update_project", "toggl.delete_project",
				"toggl.list_tasks", "toggl.create_task":
				for _, key := range []string{"workspaceId", "projectId"} {
					if err := togglPositiveInt(input, key); err != nil {
						return err
					}
				}
			case "toggl.get_task", "toggl.update_task", "toggl.delete_task":
				for _, key := range []string{"workspaceId", "projectId", "taskId"} {
					if err := togglPositiveInt(input, key); err != nil {
						return err
					}
				}
			case "toggl.update_tag", "toggl.delete_tag":
				for _, key := range []string{"workspaceId", "tagId"} {
					if err := togglPositiveInt(input, key); err != nil {
						return err
					}
				}
			case "toggl.get_time_entry":
				if err := togglPositiveInt(input, "timeEntryId"); err != nil {
					return err
				}
			case "toggl.update_time_entry", "toggl.stop_time_entry", "toggl.delete_time_entry":
				for _, key := range []string{"workspaceId", "timeEntryId"} {
					if err := togglPositiveInt(input, key); err != nil {
						return err
					}
				}
			}
			switch action {
			case "toggl.create_tag", "toggl.update_tag":
				if _, err := providers.ProviderInputString(input, "name"); err != nil {
					return err
				}
			}
			return nil
		},
		Prepare: func(action string, input map[string]any) (map[string]any, error) {
			out := map[string]any{}
			for key, value := range input {
				out[key] = value
			}
			keys := []string{}
			switch action {
			case "toggl.create_project", "toggl.update_project":
				keys = []string{
					"name", "active", "billable", "clientId", "clientName", "color", "currency",
					"isPrivate", "isShared", "rate", "rateChangeMode", "startDate", "endDate",
					"estimatedHours", "template", "templateId",
				}
			case "toggl.create_task", "toggl.update_task":
				keys = []string{"name", "active", "estimatedSeconds", "externalReference", "userId"}
			case "toggl.create_time_entry", "toggl.update_time_entry":
				keys = []string{
					"billable", "createdWith", "description", "duration", "projectId", "start",
					"startDate", "stop", "tagIds", "tags", "taskId", "userId",
				}
			}
			for _, key := range keys {
				value, ok := input[key]
				if !ok || value == nil {
					continue
				}
				snake := togglSnakeCase(key)
				if key == "tagIds" {
					items, ok := value.([]any)
					if !ok {
						return nil, contract.Errorf(contract.ErrInvalidInput, "tagIds must be an array of positive integers.")
					}
					ids := make([]any, 0, len(items))
					for _, item := range items {
						n, ok := providers.ProviderInteger(item)
						if !ok || n <= 0 {
							return nil, contract.Errorf(contract.ErrInvalidInput, "tagIds[] must be a positive integer.")
						}
						ids = append(ids, n)
					}
					out[snake] = ids
					continue
				}
				if key == "tags" {
					items, ok := value.([]any)
					if !ok {
						return nil, contract.Errorf(contract.ErrInvalidInput, "tags must be an array of strings.")
					}
					tags := make([]any, 0, len(items))
					for _, item := range items {
						text, ok := item.(string)
						if !ok || text == "" {
							return nil, contract.Errorf(contract.ErrInvalidInput, "tags[] must be a non-empty string.")
						}
						tags = append(tags, text)
					}
					out[snake] = tags
					continue
				}
				out[snake] = value
			}
			if action == "toggl.create_time_entry" && providers.ProviderOptionalString(out, "created_with") == "" {
				out["created_with"] = "oomol-connect"
			}
			return out, nil
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			key, singular := togglOutputShape(action)
			if key == "deleted" {
				return map[string]any{"deleted": true}, nil
			}
			if key == "time_entry" && payload == nil {
				return map[string]any{"time_entry": nil}, nil
			}
			if singular {
				record, ok := payload.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Toggl response must be an object.")
				}
				if action == "toggl.get_current_user" {
					delete(record, "api_token")
				}
				return map[string]any{key: record}, nil
			}
			items, ok := payload.([]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Toggl list response must be an array.")
			}
			return map[string]any{key: items}, nil
		},
		Routes: map[string]providers.RESTRoute{
			"toggl.get_current_user": {Path: "/me"},
			"toggl.list_workspaces":  {Path: "/me/workspaces"},
			"toggl.get_workspace":    {Path: "/workspaces/{workspaceId}", PathParams: map[string]string{"workspaceId": "workspaceId"}},
			"toggl.list_projects": {
				Path: "/workspaces/{workspaceId}/projects", PathParams: map[string]string{"workspaceId": "workspaceId"},
				Query: []string{"active", "since", "page", "sort_field", "sort_order", "per_page", "search"},
			},
			"toggl.get_project": {
				Path:       "/workspaces/{workspaceId}/projects/{projectId}",
				PathParams: map[string]string{"workspaceId": "workspaceId", "projectId": "projectId"},
			},
			"toggl.create_project": {
				Method: http.MethodPost, Path: "/workspaces/{workspaceId}/projects",
				PathParams: map[string]string{"workspaceId": "workspaceId"},
				Body: []string{
					"name", "active", "billable", "client_id", "client_name", "color", "currency",
					"is_private", "is_shared", "rate", "rate_change_mode", "start_date", "end_date",
					"estimated_hours", "template", "template_id",
				},
			},
			"toggl.update_project": {
				Method: http.MethodPut, Path: "/workspaces/{workspaceId}/projects/{projectId}",
				PathParams: map[string]string{"workspaceId": "workspaceId", "projectId": "projectId"},
				Body: []string{
					"name", "active", "billable", "client_id", "client_name", "color", "currency",
					"is_private", "is_shared", "rate", "rate_change_mode", "start_date", "end_date",
					"estimated_hours", "template", "template_id",
				},
			},
			"toggl.delete_project": {
				Method: http.MethodDelete, Path: "/workspaces/{workspaceId}/projects/{projectId}",
				PathParams: map[string]string{"workspaceId": "workspaceId", "projectId": "projectId"},
			},
			"toggl.list_tasks": {
				Path:       "/workspaces/{workspaceId}/projects/{projectId}/tasks",
				PathParams: map[string]string{"workspaceId": "workspaceId", "projectId": "projectId"},
				Query:      []string{"active"},
			},
			"toggl.get_task": {
				Path:       "/workspaces/{workspaceId}/projects/{projectId}/tasks/{taskId}",
				PathParams: map[string]string{"workspaceId": "workspaceId", "projectId": "projectId", "taskId": "taskId"},
			},
			"toggl.create_task": {
				Method: http.MethodPost, Path: "/workspaces/{workspaceId}/projects/{projectId}/tasks",
				PathParams: map[string]string{"workspaceId": "workspaceId", "projectId": "projectId"},
				Body:       []string{"name", "active", "estimated_seconds", "external_reference", "user_id"},
			},
			"toggl.update_task": {
				Method: http.MethodPut, Path: "/workspaces/{workspaceId}/projects/{projectId}/tasks/{taskId}",
				PathParams: map[string]string{"workspaceId": "workspaceId", "projectId": "projectId", "taskId": "taskId"},
				Body:       []string{"name", "active", "estimated_seconds", "external_reference", "user_id"},
			},
			"toggl.delete_task": {
				Method: http.MethodDelete, Path: "/workspaces/{workspaceId}/projects/{projectId}/tasks/{taskId}",
				PathParams: map[string]string{"workspaceId": "workspaceId", "projectId": "projectId", "taskId": "taskId"},
			},
			"toggl.list_tags": {
				Path: "/workspaces/{workspaceId}/tags", PathParams: map[string]string{"workspaceId": "workspaceId"},
				Query: []string{"page", "per_page", "search"},
			},
			"toggl.create_tag": {
				Method: http.MethodPost, Path: "/workspaces/{workspaceId}/tags",
				PathParams: map[string]string{"workspaceId": "workspaceId"},
				Body:       []string{"name"},
			},
			"toggl.update_tag": {
				Method: http.MethodPut, Path: "/workspaces/{workspaceId}/tags/{tagId}",
				PathParams: map[string]string{"workspaceId": "workspaceId", "tagId": "tagId"},
				Body:       []string{"name"},
			},
			"toggl.delete_tag": {
				Method: http.MethodDelete, Path: "/workspaces/{workspaceId}/tags/{tagId}",
				PathParams: map[string]string{"workspaceId": "workspaceId", "tagId": "tagId"},
			},
			"toggl.list_time_entries": {
				Path:  "/me/time_entries",
				Query: []string{"since", "before", "start_date", "end_date"},
			},
			"toggl.get_current_time_entry": {Path: "/me/time_entries/current"},
			"toggl.get_time_entry":         {Path: "/me/time_entries/{timeEntryId}", PathParams: map[string]string{"timeEntryId": "timeEntryId"}},
			"toggl.create_time_entry": {
				Method: http.MethodPost, Path: "/workspaces/{workspaceId}/time_entries",
				PathParams: map[string]string{"workspaceId": "workspaceId"},
				Body: []string{
					"billable", "created_with", "description", "duration", "project_id", "start",
					"start_date", "stop", "tag_ids", "tags", "task_id", "user_id",
				},
			},
			"toggl.update_time_entry": {
				Method: http.MethodPut, Path: "/workspaces/{workspaceId}/time_entries/{timeEntryId}",
				PathParams: map[string]string{"workspaceId": "workspaceId", "timeEntryId": "timeEntryId"},
				Body: []string{
					"billable", "created_with", "description", "duration", "project_id", "start",
					"start_date", "stop", "tag_ids", "tags", "task_id", "user_id",
				},
			},
			"toggl.stop_time_entry": {
				Method: http.MethodPatch, Path: "/workspaces/{workspaceId}/time_entries/{timeEntryId}/stop",
				PathParams: map[string]string{"workspaceId": "workspaceId", "timeEntryId": "timeEntryId"},
			},
			"toggl.delete_time_entry": {
				Method: http.MethodDelete, Path: "/workspaces/{workspaceId}/time_entries/{timeEntryId}",
				PathParams: map[string]string{"workspaceId": "workspaceId", "timeEntryId": "timeEntryId"},
			},
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func togglPositiveInt(input map[string]any, key string) error {
	value, ok, err := providers.ProviderOptionalInt(input, key)
	if err != nil || !ok || value <= 0 {
		return contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", key)
	}
	return nil
}

func togglOutputShape(action string) (string, bool) {
	switch action {
	case "toggl.get_current_user":
		return "user", true
	case "toggl.list_workspaces":
		return "workspaces", false
	case "toggl.get_workspace":
		return "workspace", true
	case "toggl.list_projects":
		return "projects", false
	case "toggl.get_project", "toggl.create_project", "toggl.update_project":
		return "project", true
	case "toggl.list_tasks":
		return "tasks", false
	case "toggl.get_task", "toggl.create_task", "toggl.update_task":
		return "task", true
	case "toggl.list_tags":
		return "tags", false
	case "toggl.create_tag", "toggl.update_tag":
		return "tag", true
	case "toggl.list_time_entries":
		return "time_entries", false
	case "toggl.get_current_time_entry", "toggl.get_time_entry", "toggl.create_time_entry",
		"toggl.update_time_entry", "toggl.stop_time_entry":
		return "time_entry", true
	default:
		return "deleted", false
	}
}

func togglSnakeCase(key string) string {
	out := make([]byte, 0, len(key)+4)
	for i := range key {
		char := key[i]
		if char >= 'A' && char <= 'Z' {
			out = append(out, '_', char+'a'-'A')
			continue
		}
		out = append(out, char)
	}
	return string(out)
}
