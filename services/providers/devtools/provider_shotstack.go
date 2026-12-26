package devtools

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const shotstackAPIBaseURL = "https://api.shotstack.io/edit/v1"

type shotstackExecutor struct {
	client  *http.Client
	baseURL string
}

func NewShotstackExecutor() *shotstackExecutor {
	return &shotstackExecutor{client: http.DefaultClient, baseURL: shotstackAPIBaseURL}
}

var shotstackRoutes = map[string]providers.RESTRoute{
	"shotstack.render_edit": {
		Method:   http.MethodPost,
		Path:     "/render",
		Required: []string{"edit"},
		Body:     []string{"edit"},
	},
	"shotstack.get_render": {
		Method:     http.MethodGet,
		Path:       "/render/{id}",
		PathParams: map[string]string{"id": "id"},
		Query:      []string{"data", "merged"},
	},
}

func (e *shotstackExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	return providers.ExecuteREST(ctx, e.client, providers.RESTSpec{
		Label:   "Shotstack",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("x-api-key", ""),
		Routes:  shotstackRoutes,
		Message: func(payload any, status int) string {
			return providers.ProviderErrorMessage(payload)
		},
		Transform: shotstackTransform,
	}, req)
}

func shotstackTransform(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Shotstack returned an invalid payload.")
	}
	response, ok := object["response"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Shotstack response is missing response data.")
	}
	if action == "shotstack.render_edit" {
		id, _ := response["id"].(string)
		message, _ := response["message"].(string)
		if id == "" || message == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Shotstack render response is missing id and message.")
		}
		return map[string]any{"render": map[string]any{"id": id, "message": message}}, nil
	}

	id, _ := response["id"].(string)
	status, _ := response["status"].(string)
	if id == "" || status == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Shotstack render response is missing id and status.")
	}
	render := map[string]any{
		"id":     id,
		"status": status,
		"url":    providers.ProviderNullableString(response["url"]),
	}
	for _, key := range []string{"poster", "thumbnail", "owner", "plan", "error", "created", "updated"} {
		if value, ok := response[key].(string); ok {
			render[key] = value
		}
	}
	for _, key := range []string{"duration", "renderTime"} {
		if value, ok := response[key].(float64); ok {
			render[key] = value
		}
	}
	if data, ok := response["data"].(map[string]any); ok {
		render["data"] = data
	}
	return map[string]any{"render": render}, nil
}
