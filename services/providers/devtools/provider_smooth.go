package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const smoothAPIBaseURL = "https://api.smooth.sh/api/v1"

type smoothExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSmoothExecutor() *smoothExecutor {
	return &smoothExecutor{client: http.DefaultClient, baseURL: smoothAPIBaseURL}
}

func (e *smoothExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Smooth", providers.APIKeyHeader("apikey", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	action := strings.TrimPrefix(req.ActionID, "smooth.")
	profileAction := strings.HasSuffix(action, "profile") || strings.HasSuffix(action, "profiles")
	resource := "task"
	if profileAction {
		resource = "profile"
	}
	path := "/" + resource
	method := http.MethodGet
	query := url.Values{}
	var body any

	switch action {
	case "submit_task", "create_profile":
		method = http.MethodPost
		body = input
	case "cancel_task", "delete_profile":
		method = http.MethodDelete
		idKey := "task_id"
		if profileAction {
			idKey = "profile_id"
		}
		id, err := providers.ProviderInputString(input, idKey)
		if err != nil || id == "." || id == ".." {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Resource ID must not be a dot segment")
		}
		path += "/" + providers.JSEncode(id)
	case "get_task":
		idKey := "task_id"
		if profileAction {
			idKey = "profile_id"
		}
		id, err := providers.ProviderInputString(input, idKey)
		if err != nil || id == "." || id == ".." {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Resource ID must not be a dot segment")
		}
		path += "/" + providers.JSEncode(id)
		smoothSetQuery(query, input, "event_t", "downloads")
	case "list_tasks":
		smoothSetQuery(query, input, "t", "l")
	case "list_profiles":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"apikey": secret}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONObject(raw, "Smooth")
	if status < 200 || status >= 300 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Smooth")
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	result := payload["r"]
	if action == "list_tasks" || action == "list_profiles" {
		items, ok := result.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Smooth returned an invalid list")
		}
		if action == "list_tasks" {
			return map[string]any{"tasks": items}, nil
		}
		return map[string]any{"profiles": items}, nil
	}
	if method == http.MethodDelete {
		success, ok := result.(bool)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Smooth returned an invalid operation result")
		}
		return map[string]any{"success": success}, nil
	}
	object, ok := result.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Smooth response result must be an object")
	}
	if id, _ := object["id"].(string); strings.TrimSpace(id) == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Smooth response is missing an ID")
	}
	if action != "create_profile" {
		if statusText, _ := object["status"].(string); strings.TrimSpace(statusText) == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Smooth task is missing status")
		}
	}
	return object, nil
}

func smoothSetQuery(query url.Values, input map[string]any, names ...string) {
	for _, name := range names {
		if value := input[name]; value != nil {
			query.Set(name, providers.ProviderStringValue(value))
		}
	}
}
