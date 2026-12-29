package ai

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const langbaseAPIBaseURL = "https://api.langbase.com"

// langbaseExecutor implements the Langbase memory actions.
type langbaseExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLangbaseExecutor() *langbaseExecutor {
	return &langbaseExecutor{client: http.DefaultClient, baseURL: langbaseAPIBaseURL}
}

func (e *langbaseExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Langbase", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var method, path string
	var body map[string]any
	switch req.ActionID {
	case "langbase.list_memories":
		path = "/v1/memory"
	case "langbase.create_memory":
		method, path = http.MethodPost, "/v1/memory"
		name, nameErr := providers.ProviderInputString(req.Input, "name")
		if nameErr != nil {
			err = nameErr
		}
		body = map[string]any{"name": name}
		for _, field := range []string{"description", "embedding_model", "chunk_size", "chunk_overlap", "top_k"} {
			if value, ok := req.Input[field]; ok {
				body[field] = value
			}
		}
	case "langbase.delete_memory":
		method = http.MethodDelete
		var name string
		name, err = providers.ProviderInputString(req.Input, "memoryName")
		path = "/v1/memory/" + url.PathEscape(name)
	case "langbase.retrieve_memory":
		method, path = http.MethodPost, "/v1/memory/retrieve"
		query, queryErr := providers.ProviderInputString(req.Input, "query")
		memory, memoryErr := providers.ProviderInputString(req.Input, "memory")
		if queryErr != nil {
			err = queryErr
		} else if memoryErr != nil {
			err = memoryErr
		}
		body = map[string]any{"query": query, "memory": memory}
		if value, ok := req.Input["topK"]; ok {
			body["topK"] = value
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if err != nil {
		return nil, err
	}

	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	if method == "" {
		method = http.MethodGet
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: strings.TrimRight(e.baseURL, "/") + path, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Langbase")
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "langbase.list_memories":
		items, _ := value.([]any)
		if items == nil {
			items = []any{}
		}
		memories := make([]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Langbase returned an invalid memory entry.")
			}
			memories = append(memories, langbaseMemorySummary(record))
		}
		return map[string]any{"memories": memories}, nil
	case "langbase.create_memory":
		record, ok := value.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Langbase returned an invalid created memory.")
		}
		return map[string]any{"memory": langbaseMemorySummary(record)}, nil
	case "langbase.delete_memory":
		record, _ := value.(map[string]any)
		return map[string]any{"success": record["success"] == true}, nil
	default:
		items, _ := value.([]any)
		if items == nil {
			items = []any{}
		}
		matches := make([]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Langbase returned an invalid memory match.")
			}
			text, _ := record["text"].(string)
			similarity, _ := record["similarity"].(float64)
			meta := map[string]string{}
			if rawMeta, ok := record["meta"].(map[string]any); ok {
				for k, v := range rawMeta {
					if s, ok := v.(string); ok {
						meta[k] = s
					}
				}
			}
			matches = append(matches, map[string]any{"text": text, "similarity": similarity, "meta": meta})
		}
		return map[string]any{"matches": matches}, nil
	}
}

func langbaseMemorySummary(record map[string]any) map[string]any {
	return map[string]any{
		"name":        providers.ProviderNullableString(record["name"]),
		"description": providers.ProviderNullableString(record["description"]),
		"raw":         record,
	}
}
