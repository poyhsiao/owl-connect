package productivity

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const teamcampBaseURL = "https://api.teamcamp.app/v1.0"

type teamcampExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTeamcampExecutor() *teamcampExecutor {
	return &teamcampExecutor{client: http.DefaultClient, baseURL: teamcampBaseURL}
}

type teamcampRoute struct {
	method string
	path   string
	params map[string]string
	query  []string
	body   []string
	key    string
	list   bool
}

var teamcampRoutes = map[string]teamcampRoute{
	"teamcamp.list_projects":      {path: "/project", key: "projects", list: true},
	"teamcamp.get_project":        {path: "/project/{projectId}", params: map[string]string{"projectId": "projectId"}, key: "project"},
	"teamcamp.list_tasks":         {path: "/task", query: []string{"projectId", "complete"}, key: "tasks", list: true},
	"teamcamp.get_task":           {path: "/task/{taskId}", params: map[string]string{"taskId": "taskId"}, key: "task"},
	"teamcamp.post_task_comment":  {method: http.MethodPost, path: "/task/{taskId}/comments", params: map[string]string{"taskId": "taskId"}, body: []string{"content"}, key: "comment"},
	"teamcamp.list_company_users": {path: "/company/users", key: "users", list: true},
	"teamcamp.list_customers":     {path: "/company/customers", key: "customers", list: true},
}

func (e *teamcampExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := teamcampRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	spec := providers.RESTSpec{
		Label:   "Teamcamp",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("apiKey", ""),
		StatusError: func(status int, message string) error {
			if status == http.StatusTooManyRequests {
				return providers.ProviderStatusError(status, message)
			}
			if status >= 400 && status < 500 {
				return contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}
			return providers.ProviderStatusError(http.StatusBadGateway, message)
		},
		Message: func(payload any, status int) string {
			if message := providers.ProviderRESTPayloadMessage(payload); message != "" {
				return message
			}
			return "Teamcamp request failed with HTTP " + http.StatusText(status)
		},
		Validate: func(action string, input map[string]any) error {
			for name := range route.params {
				if _, err := providers.ProviderInputString(input, name); err != nil {
					return err
				}
			}
			switch action {
			case "teamcamp.list_tasks":
				_, err := providers.ProviderInputString(input, "projectId")
				return err
			case "teamcamp.post_task_comment":
				_, err := providers.ProviderInputString(input, "content")
				return err
			}
			return nil
		},
		Transform: func(_ string, payload any, _ http.Header, _ map[string]any) (any, error) {
			if route.list {
				items, ok := payload.([]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Teamcamp %s response must be an array.", route.key)
				}
				for _, item := range items {
					if _, ok := item.(map[string]any); !ok {
						return nil, contract.Errorf(contract.ErrProviderRequest, "Teamcamp %s item must be an object.", route.key)
					}
				}
				return map[string]any{route.key: items, "raw": items}, nil
			}
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Teamcamp %s response must be an object.", route.key)
			}
			return map[string]any{route.key: record, "raw": record}, nil
		},
		Routes: map[string]providers.RESTRoute{},
	}
	for id, r := range teamcampRoutes {
		spec.Routes[id] = providers.RESTRoute{
			Method: r.method, Path: r.path, PathParams: r.params, Query: r.query, Body: r.body,
		}
	}
	return providers.ExecuteREST(ctx, e.client, spec, req)
}
