package ai

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const vidaAPIBaseURL = "https://api.vida.dev"

type vidaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewVidaExecutor() *vidaExecutor {
	return &vidaExecutor{client: http.DefaultClient, baseURL: vidaAPIBaseURL}
}

var vidaRoutes = map[string]providers.RESTRoute{
	"vida.get_account": {
		Path:  "/api/v2/account",
		Query: []string{"targetAccountId"},
	},
	"vida.get_daily_counts": {
		Path:  "/api/v2/tasks/dailyCounts",
		Query: []string{"targetAccountId"},
	},
	"vida.get_task": {
		Path:       "/api/v2/tasks/{taskId}",
		PathParams: map[string]string{"taskId": "taskId"},
		Query:      []string{"targetAccountId"},
	},
	"vida.get_task_statistics": {
		Path:  "/api/v2/tasks/stats",
		Query: []string{"targetAccountId"},
	},
	"vida.list_tasks": {
		Path: "/api/v2/tasks",
		Query: []string{
			"limit", "offset", "since", "until", "sort", "order", "externalTaskId", "targetAccountId",
		},
	},
}

func (e *vidaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	return providers.ExecuteREST(ctx, e.client, providers.RESTSpec{
		Label:   "Vida",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyQuery("token"),
		Routes:  vidaRoutes,
		Message: func(payload any, _ int) string {
			return providers.ProviderRESTPayloadMessage(payload)
		},
	}, req)
}
