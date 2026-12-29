package ai

import (
	"context"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

const manusBaseURL = "https://api.manus.ai"

type manusOperation struct {
	method    string
	path      string
	queryKeys []string
	body      func(map[string]any) (any, error)
}

var manusOperations = map[string]manusOperation{
	"manus.create_task": {method: http.MethodPost, path: "/v2/task.create", body: manusCreateTaskBody},
	"manus.get_task":    {method: http.MethodGet, path: "/v2/task.detail", queryKeys: []string{"task_id"}},
	"manus.list_tasks": {method: http.MethodGet, path: "/v2/task.list",
		queryKeys: []string{"limit", "cursor", "order", "scope", "agent_id", "project_id"}},
	"manus.list_task_messages": {method: http.MethodGet, path: "/v2/task.listMessages",
		queryKeys: []string{"task_id", "limit", "cursor", "order", "verbose", "slides_format"}},
	"manus.send_message":                {method: http.MethodPost, path: "/v2/task.sendMessage", body: manusSendMessageBody},
	"manus.stop_task":                   {method: http.MethodPost, path: "/v2/task.stop"},
	"manus.delete_task":                 {method: http.MethodPost, path: "/v2/task.delete"},
	"manus.update_task":                 {method: http.MethodPost, path: "/v2/task.update"},
	"manus.confirm_task_action":         {method: http.MethodPost, path: "/v2/task.confirmAction"},
	"manus.create_project":              {method: http.MethodPost, path: "/v2/project.create"},
	"manus.list_projects":               {method: http.MethodGet, path: "/v2/project.list"},
	"manus.list_connectors":             {method: http.MethodGet, path: "/v2/connector.list"},
	"manus.list_skills":                 {method: http.MethodGet, path: "/v2/skill.list", queryKeys: []string{"project_id"}},
	"manus.list_agents":                 {method: http.MethodGet, path: "/v2/agent.list"},
	"manus.get_agent":                   {method: http.MethodGet, path: "/v2/agent.detail", queryKeys: []string{"agent_id"}},
	"manus.update_agent":                {method: http.MethodPost, path: "/v2/agent.update"},
	"manus.list_online_browser_clients": {method: http.MethodGet, path: "/v2/browser.onlineList"},
}

type manusExecutor struct {
	client  *http.Client
	baseURL string
}

func NewManusExecutor() *manusExecutor {
	return &manusExecutor{client: http.DefaultClient, baseURL: manusBaseURL}
}

func (e *manusExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	operation, ok := manusOperations[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Manus", providers.APIKeyHeader("x-manus-api-key", ""))
	if err != nil {
		return nil, err
	}

	target := e.baseURL + operation.path
	if operation.method == http.MethodGet {
		query := url.Values{}
		for _, key := range operation.queryKeys {
			if value := req.Input[key]; value != nil {
				query.Set(key, providers.ProviderQueryString(value))
			}
		}
		if len(query) > 0 {
			target += "?" + query.Encode()
		}
	}
	call := providers.ProviderCall{
		Method:  operation.method,
		URL:     target,
		Headers: map[string]string{"x-manus-api-key": auth.HeaderValue},
	}
	if operation.body != nil {
		body, err := operation.body(req.Input)
		if err != nil {
			return nil, err
		}
		call.Body = body
	} else if operation.method == http.MethodPost {
		call.Body = req.Input
	}

	raw, status, err := providers.ProviderRESTCall(ctx, e.client, call, "Manus", secret, true)
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if record, ok := payload.(map[string]any); ok && record["ok"] == false {
		return nil, manusError(status, record, secret)
	}

	return payload, nil
}

func manusError(status int, record map[string]any, secret string) error {
	message := "Manus request failed"
	if errorObject, ok := record["error"].(map[string]any); ok {
		if text, ok := errorObject["message"].(string); ok && text != "" {
			message = text
		}
	} else if text, ok := record["message"].(string); ok && text != "" {
		message = text
	} else if text, ok := record["error"].(string); ok && text != "" {
		message = text
	}
	message = providers.ProviderRedactKey(message, secret)
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

func manusCreateTaskBody(input map[string]any) (any, error) {
	message, err := manusBuildMessage(input)
	if err != nil {
		return nil, err
	}
	body := make(map[string]any, len(input))
	for key, value := range input {
		switch key {
		case "content", "connectors", "enable_skills", "force_skills", "message":
		default:
			body[key] = value
		}
	}
	body["message"] = message

	return body, nil
}

func manusSendMessageBody(input map[string]any) (any, error) {
	if _, err := providers.ProviderInputString(input, "task_id"); err != nil {
		return nil, err
	}
	message, err := manusBuildMessage(input)
	if err != nil {
		return nil, err
	}
	body := make(map[string]any, len(input))
	for key, value := range input {
		switch key {
		case "task_id", "content", "connectors", "enable_skills", "force_skills", "message":
		default:
			body[key] = value
		}
	}
	body["task_id"] = input["task_id"]
	body["message"] = message

	return body, nil
}

func manusBuildMessage(input map[string]any) (any, error) {
	if explicit, ok := input["message"].(map[string]any); ok {
		return explicit, nil
	}
	if input["content"] == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "message or content is required.")
	}

	return providers.ProviderCompactMap(providers.ProviderPickMap(input,
		"content", "connectors", "enable_skills", "force_skills")), nil
}
