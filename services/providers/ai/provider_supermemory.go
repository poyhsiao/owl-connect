package ai

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const supermemoryAPIBaseURL = "https://api.supermemory.ai"

type supermemoryExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSupermemoryExecutor() *supermemoryExecutor {
	return &supermemoryExecutor{client: http.DefaultClient, baseURL: supermemoryAPIBaseURL}
}

func (e *supermemoryExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Supermemory", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodGet
	path := ""
	var body any
	switch req.ActionID {
	case "supermemory.create_memories":
		method, path, body = http.MethodPost, "/v4/memories", input
	case "supermemory.add_document":
		method, path, body = http.MethodPost, "/v3/documents", input
	case "supermemory.get_document", "supermemory.delete_document":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "id is required")
		}
		path = "/v3/documents/" + providers.JSEncode(id)
		if req.ActionID == "supermemory.delete_document" {
			method = http.MethodDelete
		}
	case "supermemory.search":
		method, path, body = http.MethodPost, "/v4/search", input
	case "supermemory.get_profile":
		method, path, body = http.MethodPost, "/v4/profile", input
	case "supermemory.update_memory", "supermemory.forget_memory":
		memoryID, err := providers.ProviderInputString(input, "memoryId")
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "memoryId is required")
		}
		payload := make(map[string]any, len(input))
		for key, value := range input {
			if key != "memoryId" && value != nil {
				payload[key] = value
			}
		}
		payload["id"] = memoryID
		path, body = "/v4/memories", payload
		if req.ActionID == "supermemory.update_memory" {
			method = http.MethodPatch
		} else {
			method = http.MethodDelete
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.ProviderRESTCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: e.baseURL + path, Headers: headers, Body: body,
	}, "Supermemory", secret, false)
	if err != nil {
		return nil, err
	}
	if req.ActionID == "supermemory.delete_document" {
		if status >= 300 {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Supermemory delete failed with status %d.", status), secret)
		}
		return map[string]any{"id": input["id"], "deleted": true}, nil
	}
	value, err := providers.ProviderJSONValueExact(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if value == nil {
		return map[string]any{}, nil
	}
	if object, ok := value.(map[string]any); ok {
		return object, nil
	}
	return map[string]any{"raw": value}, nil
}
