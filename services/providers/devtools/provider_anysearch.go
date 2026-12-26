package devtools

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	anysearchBaseURL      = "https://api.anysearch.com"
	anysearchMCPPath      = "/mcp"
	anysearchClientHeader = "connector/1.0.0"
)

// anysearchExecutor implements the AnySearch REST search and MCP tool actions.
type anysearchExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAnysearchExecutor() *anysearchExecutor {
	return &anysearchExecutor{client: http.DefaultClient, baseURL: anysearchBaseURL}
}

func (e *anysearchExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "anysearch.search", "anysearch.get_sub_domains", "anysearch.batch_search", "anysearch.extract":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, err := providers.ResolveAPIKey(req.Credentials, "AnySearch", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "anysearch.search":
		return e.search(ctx, auth, req.Input)
	case "anysearch.get_sub_domains":
		arguments, err := anysearchSubDomainsArguments(req.Input)
		if err != nil {
			return nil, err
		}
		return e.mcpTool(ctx, auth, "get_sub_domains", arguments)
	case "anysearch.batch_search":
		arguments, err := anysearchBatchArguments(req.Input)
		if err != nil {
			return nil, err
		}
		return e.mcpTool(ctx, auth, "batch_search", arguments)
	default:
		target, err := anysearchExtractURL(req.Input["url"])
		if err != nil {
			return nil, err
		}
		return e.mcpTool(ctx, auth, "extract", map[string]any{"url": target})
	}
}

func (e *anysearchExecutor) search(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	query, err := providers.ProviderInputString(input, "query")
	if err != nil {
		return nil, err
	}
	body := map[string]any{"query": query}
	if number, ok, err := providers.ProviderOptionalInt(input, "max_results"); err != nil {
		return nil, err
	} else if ok {
		body["max_results"] = number
	}
	for _, name := range []string{"domain", "tag", "zone", "language"} {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			body[name] = value
		}
	}
	if value, ok := input["content_types"]; ok && value != nil {
		items, err := anysearchStringArray(value, "content_types")
		if err != nil {
			return nil, err
		}
		body["content_types"] = items
	}
	if value, ok := input["params"]; ok && value != nil {
		record, ok := value.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "params must be an object.")
		}
		body["params"] = record
	}

	payload, err := e.post(ctx, auth, e.baseURL+"/v1/search", body, nil)
	if err != nil {
		return nil, err
	}

	return anysearchRESTPayload(payload)
}

func (e *anysearchExecutor) mcpTool(ctx context.Context, auth providers.APIKeyAuth, toolName string, arguments map[string]any) (any, error) {
	payload, err := e.post(ctx, auth, e.baseURL+anysearchMCPPath, map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      toolName,
			"arguments": arguments,
		},
	}, map[string]string{"x-anysearch-client": anysearchClientHeader})
	if err != nil {
		return nil, err
	}

	return anysearchMCPPayload(payload, toolName)
}

func (e *anysearchExecutor) post(ctx context.Context, auth providers.APIKeyAuth, target string, body map[string]any, extraHeaders map[string]string) (any, error) {
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	for name, value := range extraHeaders {
		headers[name] = value
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if decodeErr != nil {
		payload = map[string]any{"message": truncateAnysearchText(string(raw), 500)}
	}
	if status < 200 || status >= 300 {
		return nil, anysearchStatusError(status, payload, auth.HeaderValue)
	}

	return payload, nil
}

func anysearchSubDomainsArguments(input map[string]any) (map[string]any, error) {
	if value, ok := input["domains"]; ok && value != nil {
		items, err := anysearchStringArray(value, "domains")
		if err != nil {
			return nil, err
		}
		return map[string]any{"domains": items}, nil
	}
	domain, ok := input["domain"].(string)
	if !ok || strings.TrimSpace(domain) == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "domain must be a non-empty string.")
	}

	return map[string]any{"domain": domain}, nil
}

func anysearchBatchArguments(input map[string]any) (map[string]any, error) {
	value, ok := input["queries"]
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "queries must be an array.")
	}
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "queries must be an array.")
	}
	queries := make([]map[string]any, 0, len(items))
	for index, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "queries[%d] must be an object.", index)
		}
		query, ok := record["query"].(string)
		if !ok || strings.TrimSpace(query) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "queries[%d].query must be a non-empty string.", index)
		}
		entry := map[string]any{"query": query}
		for _, name := range []string{"domain", "sub_domain"} {
			if text, ok := record[name].(string); ok && text != "" {
				entry[name] = text
			}
		}
		if params, ok := record["sub_domain_params"].(map[string]any); ok {
			entry["sub_domain_params"] = params
		}
		if number, ok, err := providers.ProviderOptionalInt(record, "max_results"); err != nil {
			return nil, err
		} else if ok {
			entry["max_results"] = number
		}
		queries = append(queries, entry)
	}

	return map[string]any{"queries": queries}, nil
}

func anysearchExtractURL(value any) (string, error) {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "url must be a non-empty string.")
	}
	parsed, err := url.Parse(text)
	if err != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "url must be a valid URL.")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", contract.Errorf(contract.ErrInvalidInput, "url must use http or https.")
	}

	return text, nil
}

func anysearchStringArray(value any, name string) ([]string, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array.", name)
	}
	result := make([]string, 0, len(items))
	for index, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s[%d] must be a non-empty string.", name, index)
		}
		result = append(result, text)
	}

	return result, nil
}

func anysearchRESTPayload(payload any) (any, error) {
	envelope, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AnySearch returned an invalid response.")
	}
	data, dataOK := envelope["data"].(map[string]any)
	metadata, metadataOK := data["metadata"].(map[string]any)
	requestID, _ := envelope["request_id"].(string)
	if requestID == "" {
		requestID, _ = metadata["request_id"].(string)
	}
	code, _ := envelope["code"].(float64)
	if code != 0 || !dataOK || !metadataOK || requestID == "" {
		message := anysearchErrorMessage(payload)
		if message == "" {
			message = "AnySearch returned an invalid response."
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}

	results, err := anysearchResults(data["results"])
	if err != nil {
		return nil, err
	}
	totalResults, ok := anysearchNonNegativeInteger(metadata["total_results"])
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AnySearch response metadata.total_results must be a non-negative integer.")
	}
	searchTimeMs, ok := anysearchNonNegativeInteger(metadata["search_time_ms"])
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AnySearch response metadata.search_time_ms must be a non-negative integer.")
	}
	normalizedMetadata := map[string]any{"total_results": totalResults, "search_time_ms": searchTimeMs}
	for key, value := range metadata {
		if key != "request_id" && key != "total_results" && key != "search_time_ms" {
			normalizedMetadata[key] = value
		}
	}
	out := map[string]any{}
	for key, value := range data {
		out[key] = value
	}
	out["results"] = results
	out["metadata"] = normalizedMetadata
	out["request_id"] = requestID

	return out, nil
}

func anysearchResults(value any) ([]map[string]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AnySearch response results must be an array.")
	}
	results := make([]map[string]any, 0, len(items))
	for index, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "AnySearch result %d must be an object.", index)
		}
		for _, field := range []string{"title", "url", "snippet", "content"} {
			if _, ok := record[field].(string); !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "AnySearch response results[%d].%s must be a string.", index, field)
			}
		}
		results = append(results, record)
	}

	return results, nil
}

func anysearchMCPPayload(payload any, toolName string) (any, error) {
	envelope, ok := payload.(map[string]any)
	if !ok || envelope["jsonrpc"] != "2.0" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AnySearch returned an invalid MCP response.")
	}
	if rpcError, ok := envelope["error"].(map[string]any); ok {
		message, _ := rpcError["message"].(string)
		if message == "" {
			message = "AnySearch MCP request failed."
		}
		code, _ := rpcError["code"].(float64)
		if code == -32602 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}
	result, ok := envelope["result"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AnySearch returned an invalid MCP result.")
	}
	content := anysearchMCPTextContent(result["content"])
	if result["isError"] == true {
		return nil, anysearchMCPToolError(toolName, content)
	}
	if content == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AnySearch MCP result has no text content.")
	}
	metadata, _ := result["_meta"].(map[string]any)
	if toolName == "batch_search" {
		rawIDs, ok := metadata["request_ids"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "AnySearch batch search result has invalid request identifiers.")
		}
		requestIDs := make([]string, 0, len(rawIDs))
		for _, item := range rawIDs {
			text, ok := item.(string)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "AnySearch batch search result has invalid request identifiers.")
			}
			requestIDs = append(requestIDs, text)
		}
		if len(requestIDs) == 0 || len(requestIDs) > 5 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "AnySearch batch search result has invalid request identifiers.")
		}
		return map[string]any{"content": content, "request_ids": requestIDs}, nil
	}
	requestID, _ := metadata["request_id"].(string)
	if requestID == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AnySearch %s result has no request identifier.", toolName)
	}

	return map[string]any{"content": content, "request_id": requestID}, nil
}

func anysearchMCPTextContent(value any) string {
	items, ok := value.([]any)
	if !ok {
		return ""
	}
	texts := make([]string, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok || record["type"] != "text" {
			continue
		}
		if text, ok := record["text"].(string); ok {
			texts = append(texts, text)
		}
	}

	return strings.Join(texts, "\n\n")
}

func anysearchMCPToolError(toolName, content string) error {
	message := content
	if message == "" {
		message = fmt.Sprintf("AnySearch MCP tool %s returned an error.", toolName)
	}
	symbol := ""
	if firstLine, _, _ := strings.Cut(message, "\n"); !strings.Contains(firstLine, " ") {
		symbol = strings.TrimSpace(firstLine)
	}
	switch symbol {
	case "daily_free_quota_exhausted", "quota_exhausted", "rate_limit_exceeded", "rate_limit_exceeded_user", "user_daily_quota_exhausted":
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case "account_disabled", "expired_api_key", "invalid_api_key", "invalid_auth_header":
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	case "extract_unsupported_content", "invalid_extract_url", "invalid_request", "private_capability_not_enabled":
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	normalized := strings.ToLower(message)
	switch {
	case strings.Contains(normalized, "quota") || strings.Contains(normalized, "rate limit"):
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case strings.Contains(normalized, "invalid api key") || strings.Contains(normalized, "unauthorized") || strings.Contains(normalized, "expired api key"):
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	case strings.Contains(normalized, "invalid") || strings.Contains(normalized, "required") ||
		strings.Contains(normalized, "must ") || strings.Contains(normalized, "unsupported content"):
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}
}

func anysearchStatusError(status int, payload any, secret string) error {
	message := providers.ProviderRedactKey(anysearchErrorMessage(payload), secret)
	if message == "" {
		message = fmt.Sprintf("AnySearch request failed with status %d.", status)
	}
	switch {
	case status == http.StatusPaymentRequired || status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case status == http.StatusForbidden && (anysearchErrorSymbol(payload) == "private_capability_not_enabled" || strings.Contains(strings.ToLower(message), "private capability")):
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	case status == http.StatusBadRequest || status == http.StatusUnsupportedMediaType:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func anysearchErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if message, ok := record["message"].(string); ok {
		return message
	}
	if text, ok := record["error"].(string); ok {
		return text
	}
	if nested, ok := record["error"].(map[string]any); ok {
		if message, ok := nested["message"].(string); ok {
			return message
		}
	}

	return ""
}

func anysearchErrorSymbol(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	symbol, _ := record["symbol"].(string)

	return symbol
}

func anysearchNonNegativeInteger(value any) (int, bool) {
	number, ok := value.(float64)
	if !ok || number < 0 || number != float64(int(number)) {
		return 0, false
	}

	return int(number), true
}

func truncateAnysearchText(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}

	return string(runes[:limit])
}
