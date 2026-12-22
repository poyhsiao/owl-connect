package ai

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const valyuBaseURL = "https://api.valyu.ai"

// valyuExecutor implements the Valyu search action.
type valyuExecutor struct {
	client  *http.Client
	baseURL string
}

func NewValyuExecutor() *valyuExecutor {
	return &valyuExecutor{client: http.DefaultClient, baseURL: valyuBaseURL}
}

func (e *valyuExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "valyu.search" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Valyu", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	query, err := providers.ProviderInputString(req.Input, "query")
	if err != nil {
		return nil, err
	}
	body := map[string]any{"query": query}
	for _, name := range []string{
		"max_num_results", "search_type", "max_price", "relevance_threshold", "included_sources",
		"excluded_sources", "source_biases", "instructions", "is_tool_call", "response_length",
		"start_date", "end_date", "country_code", "fast_mode", "url_only",
	} {
		if value, ok := req.Input[name]; ok && value != nil {
			body[name] = value
		}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL + "/v1/search",
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}

	payload := valyuPayload(raw)
	if status < 200 || status >= 300 {
		return nil, valyuStatusError(status, providers.ProviderRedactKey(valyuErrorMessage(payload, status), auth.HeaderValue))
	}
	response, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "valyu returned an invalid JSON object.")
	}

	results := []any{}
	if items, ok := response["results"].([]any); ok {
		results = make([]any, 0, len(items))
		for _, item := range items {
			normalized, err := valyuNormalizeResult(item)
			if err != nil {
				return nil, err
			}
			results = append(results, normalized)
		}
	}
	resultsBySource := map[string]any{}
	if sourceCounts, ok := response["results_by_source"].(map[string]any); ok {
		resultsBySource = sourceCounts
	}

	normalized := make(map[string]any, len(response)+3)
	for name, value := range response {
		normalized[name] = value
	}
	normalized["results"] = results
	normalized["results_by_source"] = resultsBySource
	normalized["raw"] = response

	return normalized, nil
}

func valyuPayload(raw []byte) any {
	if strings.TrimSpace(string(raw)) == "" {
		return nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return string(raw)
	}

	return payload
}

func valyuStatusError(status int, message string) error {
	switch {
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(status, message)
	case status == http.StatusBadRequest || status == http.StatusUnprocessableEntity:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func valyuErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		for _, name := range []string{"error", "message"} {
			if text, ok := record[name].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	if text := strings.TrimSpace(http.StatusText(status)); text != "" {
		return text
	}

	return "valyu request failed"
}

func valyuNormalizeResult(value any) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "valyu returned an invalid JSON object.")
	}
	result := make(map[string]any, len(record)+1)
	for _, name := range []string{"id", "title", "url", "source", "data_type", "source_type", "publication_date", "doi", "citation", "references"} {
		if text := valyuTrimmedString(record[name]); text != "" {
			result[name] = text
		}
	}
	for _, name := range []string{"content", "price", "length", "image_url", "relevance_score", "citation_count"} {
		if value, ok := record[name]; ok {
			result[name] = value
		}
	}
	if description, ok := record["description"]; ok {
		if description == nil {
			result["description"] = nil
		} else if text := valyuTrimmedString(description); text != "" {
			result["description"] = text
		}
	}
	if authors, ok := record["authors"].([]any); ok {
		names := make([]any, 0, len(authors))
		for _, author := range authors {
			names = append(names, fmt.Sprint(author))
		}
		result["authors"] = names
	}
	if metadata, ok := record["metadata"].(map[string]any); ok {
		result["metadata"] = metadata
	}
	result["raw"] = record

	return result, nil
}

func valyuTrimmedString(value any) string {
	text, ok := value.(string)
	if !ok {
		return ""
	}

	return strings.TrimSpace(text)
}
