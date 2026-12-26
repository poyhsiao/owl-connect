package ai

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const loyjoyDefaultBaseURL = "https://app-stable.loyjoy.com/api"

// loyjoyExecutor implements the LoyJoy process, view, chunk, and completion actions.
type loyjoyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLoyjoyExecutor() *loyjoyExecutor {
	return &loyjoyExecutor{client: http.DefaultClient, baseURL: loyjoyDefaultBaseURL}
}

func (e *loyjoyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "LoyJoy", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var method, path string
	var body any
	switch req.ActionID {
	case "loyjoy.list_processes":
		method, path = http.MethodGet, "/processes"
	case "loyjoy.get_process":
		id, err := providers.ProviderInputString(req.Input, "processId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/processes/"+providers.JSEncode(id)
	case "loyjoy.start_process":
		id, err := providers.ProviderInputString(req.Input, "processId")
		if err != nil {
			return nil, err
		}
		body = map[string]any{}
		if value, ok := req.Input["variables"]; ok && value != nil {
			if _, isObject := value.(map[string]any); !isObject {
				return nil, contract.Errorf(contract.ErrInvalidInput, "variables must be an object.")
			}
			body = map[string]any{"variables": value}
		}
		method, path = http.MethodPost, "/processes/start/"+providers.JSEncode(id)
	case "loyjoy.list_views":
		method, path = http.MethodGet, "/views"
	case "loyjoy.get_view":
		id, err := providers.ProviderInputString(req.Input, "viewId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/views/"+providers.JSEncode(id)
	case "loyjoy.search_chunks":
		query, err := providers.ProviderInputString(req.Input, "query")
		if err != nil {
			return nil, err
		}
		body = loyjoyCompact(map[string]any{"query": query, "folders": req.Input["folders"], "max_chunks": req.Input["maxChunks"]})
		method, path = http.MethodPost, "/chunks/search"
	case "loyjoy.create_completion":
		id, err := providers.ProviderInputString(req.Input, "processId")
		if err != nil {
			return nil, err
		}
		text, err := providers.ProviderInputString(req.Input, "text")
		if err != nil {
			return nil, err
		}
		body = loyjoyCompact(map[string]any{"text": text, "locale": req.Input["locale"]})
		method, path = http.MethodPost, "/completions/"+providers.JSEncode(id)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: e.baseURL + path, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, loyjoyErrorMessage(raw)), secret)
	}

	switch req.ActionID {
	case "loyjoy.list_processes", "loyjoy.list_views", "loyjoy.search_chunks":
		items, err := loyjoyObjectArray(raw, "LoyJoy")
		if err != nil {
			return nil, err
		}
		key := map[string]string{
			"loyjoy.list_processes": "processes",
			"loyjoy.list_views":     "views",
			"loyjoy.search_chunks":  "chunks",
		}[req.ActionID]
		return map[string]any{key: items}, nil
	case "loyjoy.create_completion":
		object, err := providers.ProviderJSONObject(raw, "LoyJoy")
		if err != nil {
			return nil, err
		}
		text := providers.ProviderStringOrEmpty(object["text"])
		if text == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "LoyJoy returned a completion without text.")
		}
		return map[string]any{"text": text}, nil
	case "loyjoy.start_process":
		value, err := providers.ProviderJSONValue(raw)
		if err != nil {
			return nil, err
		}
		return map[string]any{"variables": value}, nil
	default:
		object, err := providers.ProviderJSONObject(raw, "LoyJoy")
		if err != nil {
			return nil, err
		}
		key := map[string]string{
			"loyjoy.get_process": "process",
			"loyjoy.get_view":    "view",
		}[req.ActionID]
		return map[string]any{key: object}, nil
	}
}

func loyjoyCompact(input map[string]any) map[string]any {
	out := make(map[string]any, len(input))
	for k, v := range input {
		if v != nil {
			out[k] = v
		}
	}
	return out
}

func loyjoyObjectArray(raw []byte, label string) ([]any, error) {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	if value == nil {
		return []any{}, nil
	}
	if list, ok := value.([]any); ok {
		return list, nil
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s returned an invalid response.", label)
	}
	for _, key := range []string{"processes", "views", "chunks", "items"} {
		if list, ok := object[key].([]any); ok {
			return list, nil
		}
	}
	return nil, contract.Errorf(contract.ErrProviderRequest, "%s returned an invalid response.", label)
}

func loyjoyErrorMessage(raw []byte) string {
	object, err := providers.ProviderJSONObject(raw, "LoyJoy")
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	return providers.ProviderStringOrEmpty(object["message"])
}
