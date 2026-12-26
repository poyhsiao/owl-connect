package ai

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const moorchehAPIBaseURL = "https://api.moorcheh.ai/v1"

var moorchehNamespacePattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

type moorchehExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMoorchehExecutor() *moorchehExecutor {
	return &moorchehExecutor{client: http.DefaultClient, baseURL: moorchehAPIBaseURL}
}

func (e *moorchehExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Moorcheh", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	method, path, query, body, err := moorchehBuildRequest(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	requestURL := e.baseURL + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     requestURL,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, moorchehErrorMessage(payload)), secret)
	}

	return payload, nil
}

func moorchehBuildRequest(action string, input map[string]any) (string, string, url.Values, map[string]any, error) {
	switch action {
	case "moorcheh.create_text_namespace":
		name, err := moorchehNamespaceName(input["namespace_name"])
		if err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodPost, "/namespaces", nil, map[string]any{"namespace_name": name, "type": "text"}, nil
	case "moorcheh.list_namespaces":
		return http.MethodGet, "/namespaces", nil, nil, nil
	case "moorcheh.upload_text_documents":
		name, err := moorchehNamespaceName(input["namespace_name"])
		if err != nil {
			return "", "", nil, nil, err
		}
		documents, err := moorchehDocuments(input["documents"])
		if err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodPost, "/namespaces/" + providers.JSEncode(name) + "/documents", nil, map[string]any{"documents": documents}, nil
	case "moorcheh.get_documents", "moorcheh.delete_documents":
		name, err := moorchehNamespaceName(input["namespace_name"])
		if err != nil {
			return "", "", nil, nil, err
		}
		max := 100
		suffix := "/documents/get"
		if action == "moorcheh.delete_documents" {
			max, suffix = 1000, "/documents/delete"
		}
		ids, err := moorchehStringArray(input["ids"], "ids", max)
		if err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodPost, "/namespaces/" + providers.JSEncode(name) + suffix, nil, map[string]any{"ids": ids}, nil
	case "moorcheh.fetch_text_data":
		name, err := moorchehNamespaceName(input["namespace_name"])
		if err != nil {
			return "", "", nil, nil, err
		}
		query := url.Values{}
		if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
			return "", "", nil, nil, err
		} else if ok {
			if limit < 1 || limit > 100 {
				return "", "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 100.")
			}
			query.Set("limit", strconv.Itoa(limit))
		}
		if token, ok := input["next_token"]; ok && token != nil {
			text, err := moorchehRequiredString(token, "next_token")
			if err != nil {
				return "", "", nil, nil, err
			}
			query.Set("next_token", text)
		}
		return http.MethodGet, "/namespaces/" + providers.JSEncode(name) + "/documents/fetch-text-data", query, nil, nil
	case "moorcheh.search_text":
		body, err := moorchehSearchBody(input)
		if err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodPost, "/search", nil, body, nil
	default:
		return "", "", nil, nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func moorchehRequiredString(value any, field string) (string, error) {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string.", field)
	}

	return strings.TrimSpace(text), nil
}

func moorchehNamespaceName(value any) (string, error) {
	name, err := moorchehRequiredString(value, "namespace_name")
	if err != nil {
		return "", err
	}
	if !moorchehNamespacePattern.MatchString(name) {
		return "", contract.Errorf(contract.ErrInvalidInput, "namespace_name must contain only letters, numbers, hyphens, or underscores.")
	}

	return name, nil
}

func moorchehStringArray(value any, field string, max int) ([]string, error) {
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty array.", field)
	}
	if max > 0 && len(items) > max {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must contain at most %d items.", field, max)
	}
	result := make([]string, 0, len(items))
	for i, item := range items {
		text, err := moorchehRequiredString(item, field+"["+strconv.Itoa(i)+"]")
		if err != nil {
			return nil, err
		}
		result = append(result, text)
	}

	return result, nil
}

func moorchehDocuments(value any) ([]any, error) {
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "documents must be a non-empty array.")
	}
	result := make([]any, 0, len(items))
	for i, item := range items {
		object, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "documents[%d] must be an object.", i)
		}
		copy := make(map[string]any, len(object))
		for key, field := range object {
			copy[key] = field
		}
		if _, err := moorchehRequiredString(copy["id"], "documents["+strconv.Itoa(i)+"].id"); err != nil {
			return nil, err
		}
		if _, err := moorchehRequiredString(copy["text"], "documents["+strconv.Itoa(i)+"].text"); err != nil {
			return nil, err
		}
		result = append(result, copy)
	}

	return result, nil
}

func moorchehSearchBody(input map[string]any) (map[string]any, error) {
	query, err := moorchehRequiredString(input["query"], "query")
	if err != nil {
		return nil, err
	}
	namespaces, err := moorchehStringArray(input["namespaces"], "namespaces", 0)
	if err != nil {
		return nil, err
	}
	for i, name := range namespaces {
		namespaces[i], err = moorchehNamespaceName(name)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "namespaces[%d] must contain only letters, numbers, hyphens, or underscores.", i)
		}
	}
	body := map[string]any{"query": query, "namespaces": namespaces}
	if topK, ok, err := providers.ProviderOptionalInt(input, "top_k"); err != nil {
		return nil, err
	} else if ok {
		if topK < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "top_k must be at least 1.")
		}
		body["top_k"] = topK
	}
	kiosk, _ := input["kiosk_mode"].(bool)
	if kiosk {
		body["kiosk_mode"] = true
	}
	if threshold, ok, err := providers.ProviderOptionalNumber(input, "threshold"); err != nil {
		return nil, err
	} else if ok {
		if threshold < 0 || threshold > 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "threshold must be between 0 and 1.")
		}
		body["threshold"] = threshold
	}
	if kiosk {
		if _, exists := body["threshold"]; !exists {
			return nil, contract.Errorf(contract.ErrInvalidInput, "threshold is required in kiosk mode.")
		}
	}

	return body, nil
}

func moorchehErrorMessage(payload any) string {
	if object, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error"} {
			if text, ok := object[key].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}

	return ""
}
