package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const mem0APIBaseURL = "https://api.mem0.ai"

type mem0Executor struct {
	client  *http.Client
	baseURL string
}

func NewMem0Executor() *mem0Executor {
	return &mem0Executor{client: http.DefaultClient, baseURL: mem0APIBaseURL}
}

func (e *mem0Executor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "mem0.add_memories", "mem0.get_memories", "mem0.search_memories", "mem0.get_memory",
		"mem0.update_memory", "mem0.delete_memory", "mem0.get_memory_history",
		"mem0.get_events", "mem0.get_event", "mem0.get_users":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Mem0", providers.APIKeyHeader("Authorization", "Token "))
	if err != nil {
		return nil, err
	}

	call := func(method, path string, query url.Values, body any) (any, error) {
		return mem0Call(ctx, e.client, strings.TrimRight(e.baseURL, "/"), query, body, auth.HeaderValue, secret, method, path)
	}

	switch req.ActionID {
	case "mem0.add_memories":
		memory, _ := req.Input["memory"].(string)
		_, hasMessages := req.Input["messages"]
		if strings.TrimSpace(memory) == "" && !hasMessages {
			return nil, contract.Errorf(contract.ErrInvalidInput, "memory or messages must be provided.")
		}
		body := mem0CopyFields(req.Input, []string{
			"messages", "user_id", "agent_id", "app_id", "run_id", "org_id", "project_id", "metadata",
			"custom_categories", "enable_graph", "infer", "async_mode", "output_format", "version",
			"custom_instructions", "immutable", "timestamp", "expiration_date", "includes", "excludes",
		})
		if !hasMessages {
			body["messages"] = []any{map[string]any{"role": "user", "content": memory}}
			if _, ok := req.Input["infer"]; !ok {
				body["infer"] = false
			}
		}
		return call(http.MethodPost, "/v1/memories/", nil, body)

	case "mem0.get_memories":
		return call(http.MethodPost, "/v2/memories/", nil, mem0CopyFields(req.Input,
			[]string{"filters", "page", "page_size", "org_id", "project_id"}))

	case "mem0.search_memories":
		query, err := providers.ProviderInputString(req.Input, "query")
		if err != nil {
			return nil, err
		}
		body := mem0CopyFields(req.Input, []string{
			"filters", "top_k", "rerank", "threshold", "fields", "keyword_search",
			"filter_memories", "org_id", "project_id",
		})
		body["query"] = query
		return call(http.MethodPost, "/v2/memories/search/", nil, body)

	case "mem0.get_memory":
		memoryID, err := providers.ProviderInputString(req.Input, "memory_id")
		if err != nil {
			return nil, err
		}
		return call(http.MethodGet, "/v1/memories/"+providers.JSEncode(memoryID)+"/", nil, nil)

	case "mem0.update_memory":
		memoryID, err := providers.ProviderInputString(req.Input, "memory_id")
		if err != nil {
			return nil, err
		}
		_, hasText := req.Input["text"]
		_, hasMetadata := req.Input["metadata"]
		if !hasText && !hasMetadata {
			return nil, contract.Errorf(contract.ErrInvalidInput, "text or metadata must be provided.")
		}
		return call(http.MethodPut, "/v1/memories/"+providers.JSEncode(memoryID)+"/", nil,
			mem0CopyFields(req.Input, []string{"text", "metadata"}))

	case "mem0.delete_memory":
		memoryID, err := providers.ProviderInputString(req.Input, "memory_id")
		if err != nil {
			return nil, err
		}
		path := "/v1/memories/" + providers.JSEncode(memoryID) + "/"
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method:  http.MethodDelete,
			URL:     strings.TrimRight(e.baseURL, "/") + path,
			Headers: map[string]string{"Authorization": auth.HeaderValue},
		})
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		if status < 200 || status >= 300 {
			return nil, providers.ProviderRedactError(
				providers.ProviderStatusError(status, mem0ErrorMessage(raw)), secret)
		}
		message := "Memory deleted successfully!"
		if payload, err := providers.ProviderJSONValue(raw); err == nil {
			if object, ok := payload.(map[string]any); ok {
				if text, ok := object["message"].(string); ok && text != "" {
					message = text
				}
			}
		}
		return map[string]any{"memory_id": memoryID, "deleted": true, "message": message}, nil

	case "mem0.get_memory_history":
		memoryID, err := providers.ProviderInputString(req.Input, "memory_id")
		if err != nil {
			return nil, err
		}
		return call(http.MethodGet, "/v1/memories/"+providers.JSEncode(memoryID)+"/history/", nil, nil)

	case "mem0.get_events":
		query := url.Values{}
		for _, field := range []string{"event_type", "start_date", "end_date", "page", "page_size"} {
			if text := mem0ScalarString(req.Input[field]); text != "" {
				query.Set(field, text)
			}
		}
		return call(http.MethodGet, "/v1/events/", query, nil)

	case "mem0.get_event":
		eventID, err := providers.ProviderInputString(req.Input, "event_id")
		if err != nil {
			return nil, err
		}
		return call(http.MethodGet, "/v1/event/"+providers.JSEncode(eventID)+"/", nil, nil)

	default:
		orgID := providers.ProviderOptionalString(req.Input, "org_id")
		projectID := providers.ProviderOptionalString(req.Input, "project_id")
		if (orgID == "") != (projectID == "") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "org_id and project_id must be provided together or omitted together.")
		}
		query := url.Values{"entity_type": {"user"}}
		if orgID != "" {
			query.Set("org_id", orgID)
			query.Set("project_id", projectID)
		}
		return call(http.MethodGet, "/v1/entities/", query, nil)
	}
}

func mem0Call(ctx context.Context, client *http.Client, base string, query url.Values, body any, authorization, secret, method, path string) (any, error) {
	target := base + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"Authorization": authorization},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, mem0ErrorMessage(raw)), secret)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{}, nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, err.Error()), secret)
	}
	return payload, nil
}

func mem0ErrorMessage(raw []byte) string {
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err == nil {
		for _, key := range []string{"detail", "message", "error"} {
			if text, ok := payload[key].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}
	if text := strings.TrimSpace(string(raw)); text != "" && !strings.HasPrefix(text, "{") {
		return text
	}
	return "Mem0 request failed."
}

func mem0CopyFields(input map[string]any, fields []string) map[string]any {
	out := map[string]any{}
	for _, field := range fields {
		if value, ok := input[field]; ok && value != nil {
			out[field] = value
		}
	}
	return out
}

func mem0ScalarString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	case bool:
		return strconv.FormatBool(typed)
	default:
		return ""
	}
}
