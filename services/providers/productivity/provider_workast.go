package productivity

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const workastAPIBaseURL = "https://api.todobot.io"

type workastExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWorkastExecutor() *workastExecutor {
	return &workastExecutor{client: http.DefaultClient, baseURL: workastAPIBaseURL}
}

var workastRoutes = map[string]providers.RESTRoute{
	"workast.get_my_details": {
		Method: http.MethodGet, Path: "/user/me",
	},
	"workast.search_spaces": {
		Method: http.MethodGet, Path: "/list",
		Query: []string{"onlyUserLists", "statusIs", "includeTemplates", "type", "name", "limit", "skip", "sort"},
	},
	"workast.get_space_details": {
		Method: http.MethodGet, Path: "/list/{spaceId}",
		Required:   []string{"spaceId"},
		PathParams: map[string]string{"spaceId": "spaceId"},
	},
	"workast.get_space_tasks": {
		Method: http.MethodGet, Path: "/list/{spaceId}/task",
		Required:   []string{"spaceId"},
		PathParams: map[string]string{"spaceId": "spaceId"},
		Query:      []string{"statusIs", "skip", "limit", "order"},
	},
	"workast.get_task_details": {
		Method: http.MethodGet, Path: "/task/{taskId}",
		Required:   []string{"taskId"},
		PathParams: map[string]string{"taskId": "taskId"},
	},
	"workast.create_task": {
		Method: http.MethodPost, Path: "/list/{spaceId}/task",
		Required:     []string{"spaceId", "text"},
		PathParams:   map[string]string{"spaceId": "spaceId"},
		ForwardInput: true,
	},
	"workast.update_task": {
		Method: http.MethodPatch, Path: "/task/{taskId}",
		Required:     []string{"taskId"},
		PathParams:   map[string]string{"taskId": "taskId"},
		ForwardInput: true,
	},
	"workast.complete_task": {
		Method: http.MethodPost, Path: "/task/{taskId}/done",
		Required:   []string{"taskId"},
		PathParams: map[string]string{"taskId": "taskId"},
	},
}

var workastTaskWriteKeys = []string{"text", "description", "startDate", "dueDate", "dueDateTimezone", "dueDateTime"}

func (e *workastExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	return providers.ExecuteREST(ctx, e.client, providers.RESTSpec{
		Label:   "Workast",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Routes:  workastRoutes,
		Prepare: func(action string, input map[string]any) (map[string]any, error) {
			if action == "workast.update_task" {
				body := workastTaskBody(input, false)
				if len(body) == 0 {
					return nil, contract.Errorf(contract.ErrInvalidInput, "update_task requires at least one field to update.")
				}
				body["taskId"] = input["taskId"]
				return body, nil
			}
			if action == "workast.create_task" {
				body := workastTaskBody(input, true)
				body["spaceId"] = input["spaceId"]
				return body, nil
			}
			return input, nil
		},
		Message: func(payload any, _ int) string {
			return providers.ProviderErrorMessage(payload)
		},
		Transform: workastTransform,
	}, req)
}

func workastTaskBody(input map[string]any, includeAssigned bool) map[string]any {
	body := map[string]any{}
	for _, key := range workastTaskWriteKeys {
		if value, ok := input[key]; ok {
			body[key] = value
		}
	}
	if includeAssigned {
		if value, ok := input["assignedTo"]; ok {
			body["assignedTo"] = value
		}
		if value, ok := input["listPosition"]; ok {
			body["listPosition"] = value
		}
	}
	return body
}

func workastUnwrap(payload any, key string) (any, error) {
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Workast returned an invalid %s payload.", key)
	}
	if nested, ok := object[key].(map[string]any); ok {
		return nested, nil
	}
	return object, nil
}

func workastTransform(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
	switch action {
	case "workast.get_my_details":
		user, err := workastUnwrap(payload, "user")
		if err != nil {
			return nil, err
		}
		return map[string]any{"user": user}, nil
	case "workast.get_space_details":
		space, err := workastUnwrap(payload, "space")
		if err != nil {
			return nil, err
		}
		return map[string]any{"space": space}, nil
	case "workast.search_spaces", "workast.get_space_tasks":
		key := "spaces"
		if action == "workast.get_space_tasks" {
			key = "tasks"
		}
		items := payload
		if object, ok := payload.(map[string]any); ok {
			if array, ok := object[key].([]any); ok {
				items = array
			}
		}
		if _, ok := items.([]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Workast returned an invalid %s payload.", key)
		}
		return map[string]any{key: items}, nil
	case "workast.get_task_details", "workast.create_task", "workast.update_task", "workast.complete_task":
		task, err := workastUnwrap(payload, "task")
		if err != nil {
			return nil, err
		}
		return map[string]any{"task": task}, nil
	}
	return payload, nil
}
