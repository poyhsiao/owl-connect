package productivity

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const catsAPIBaseURL = "https://api.catsone.com/v3"

// catsExecutor implements the CATS site, candidate, company and job actions.
type catsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCatsExecutor() *catsExecutor {
	return &catsExecutor{client: http.DefaultClient, baseURL: catsAPIBaseURL}
}

func (e *catsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "cats.get_site",
		"cats.list_candidates", "cats.get_candidate", "cats.search_candidates",
		"cats.list_companies", "cats.get_company", "cats.search_companies",
		"cats.list_jobs", "cats.get_job", "cats.search_jobs":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "CATS", providers.APIKeyHeader("Authorization", "Token "))
	if err != nil {
		return nil, err
	}
	output, err := e.run(ctx, req, auth.HeaderValue)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	return output, nil
}

func (e *catsExecutor) run(ctx context.Context, req contract.ExecuteRequest, authorization string) (any, error) {
	switch req.ActionID {
	case "cats.get_site":
		payload, _, err := e.request(ctx, authorization, "/site", nil)
		if err != nil {
			return nil, err
		}

		return map[string]any{"site": catsRecord(payload), "raw": payload}, nil

	case "cats.list_candidates":
		return e.list(ctx, authorization, req.Input, "candidates")
	case "cats.list_companies":
		return e.list(ctx, authorization, req.Input, "companies")
	case "cats.list_jobs":
		return e.list(ctx, authorization, req.Input, "jobs")

	case "cats.search_candidates":
		return e.search(ctx, authorization, req.Input, "candidates")
	case "cats.search_companies":
		return e.search(ctx, authorization, req.Input, "companies")
	case "cats.search_jobs":
		return e.search(ctx, authorization, req.Input, "jobs")

	case "cats.get_candidate":
		return e.get(ctx, authorization, req.Input, "candidates", "candidate", "candidateId")
	case "cats.get_company":
		return e.get(ctx, authorization, req.Input, "companies", "company", "companyId")
	default: // cats.get_job
		return e.get(ctx, authorization, req.Input, "jobs", "job", "jobId")
	}
}

func (e *catsExecutor) list(ctx context.Context, authorization string, input map[string]any, resource string) (any, error) {
	params, err := catsPaginationParams(input)
	if err != nil {
		return nil, err
	}
	payload, headers, err := e.request(ctx, authorization, "/"+resource, params)
	if err != nil {
		return nil, err
	}

	return catsListResponse(payload, headers, resource), nil
}

func (e *catsExecutor) search(ctx context.Context, authorization string, input map[string]any, resource string) (any, error) {
	query, err := providers.ProviderInputString(input, "query")
	if err != nil {
		return nil, err
	}
	params, err := catsPaginationParams(input)
	if err != nil {
		return nil, err
	}
	params.Set("query", query)
	payload, headers, err := e.request(ctx, authorization, "/"+resource+"/search", params)
	if err != nil {
		return nil, err
	}

	return catsListResponse(payload, headers, resource), nil
}

func (e *catsExecutor) get(
	ctx context.Context,
	authorization string,
	input map[string]any,
	resource, outputField, inputField string,
) (any, error) {
	value, ok, err := providers.ProviderOptionalInt(input, inputField)
	if err != nil {
		return nil, err
	}
	if !ok || value < 1 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required", inputField)
	}
	payload, _, err := e.request(ctx, authorization, "/"+resource+"/"+strconv.Itoa(value), nil)
	if err != nil {
		return nil, err
	}

	return map[string]any{outputField: catsRecord(payload), "raw": payload}, nil
}

func (e *catsExecutor) request(
	ctx context.Context,
	authorization, path string,
	params url.Values,
) (any, http.Header, error) {
	base := e.baseURL
	if strings.TrimSpace(base) == "" {
		base = catsAPIBaseURL
	}
	requestURL := strings.TrimRight(base, "/") + path
	if encoded := params.Encode(); encoded != "" {
		requestURL += "?" + encoded
	}
	var headers http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    requestURL,
		Headers: map[string]string{
			"authorization": authorization,
			"content-type":  "application/json",
		},
		ResponseHeader: &headers,
	})
	if err != nil {
		return nil, nil, err
	}
	payload := catsPayload(raw)
	if status < 200 || status >= 300 {
		message := catsErrorMessage(payload)
		if message == "" {
			message = "cats request failed"
		}

		return nil, headers, providers.ProviderStatusError(status, message)
	}

	return payload, headers, nil
}

func catsPaginationParams(input map[string]any) (url.Values, error) {
	params := url.Values{}
	if page, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
		return nil, err
	} else if ok {
		if page < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "page must be a positive integer")
		}
		params.Set("page", strconv.Itoa(page))
	}
	if perPage, ok, err := providers.ProviderOptionalInt(input, "perPage"); err != nil {
		return nil, err
	} else if ok {
		if perPage < 1 || perPage > 100 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "perPage must be between 1 and 100")
		}
		params.Set("per_page", strconv.Itoa(perPage))
	}

	return params, nil
}

func catsPayload(raw []byte) any {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return map[string]any{}
	}
	var payload any
	if err := json.Unmarshal(trimmed, &payload); err != nil {
		return map[string]any{"message": string(trimmed)}
	}

	return payload
}

func catsErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	object, _ := payload.(map[string]any)
	for _, key := range []string{"message", "error", "detail"} {
		if text, ok := object[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}

	return ""
}

func catsRecord(payload any) map[string]any {
	record, ok := payload.(map[string]any)
	if !ok {
		return map[string]any{}
	}

	return record
}

func catsListResponse(payload any, headers http.Header, resource string) map[string]any {
	return map[string]any{
		resource:     catsListItems(payload, resource),
		"pagination": catsPagination(payload, headers),
		"raw":        payload,
	}
}

func catsListItems(payload any, resource string) []any {
	if items, ok := payload.([]any); ok {
		return catsRecords(items)
	}
	object := catsRecord(payload)
	if embedded, ok := object["_embedded"].(map[string]any); ok {
		if items, ok := embedded[resource].([]any); ok {
			return catsRecords(items)
		}
	}
	if items, ok := object[resource].([]any); ok {
		return catsRecords(items)
	}
	if items, ok := object["data"].([]any); ok {
		return catsRecords(items)
	}

	return []any{}
}

func catsRecords(items []any) []any {
	records := make([]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			records = append(records, record)
			continue
		}
		records = append(records, map[string]any{})
	}

	return records
}

func catsPagination(payload any, headers http.Header) map[string]any {
	object := catsRecord(payload)
	pagination := map[string]any{}
	if value := catsHeaderPositiveInt(headers.Get("x-pagination-page")); value != nil {
		pagination["page"] = *value
	} else if value := catsPositiveInt(object["page"]); value != nil {
		pagination["page"] = *value
	}
	if value := catsHeaderPositiveInt(headers.Get("x-pagination-per-page")); value != nil {
		pagination["perPage"] = *value
	} else if value := catsPositiveInt(object["per_page"]); value != nil {
		pagination["perPage"] = *value
	} else if value := catsPositiveInt(object["perPage"]); value != nil {
		pagination["perPage"] = *value
	} else if value := catsPositiveInt(object["count"]); value != nil {
		pagination["perPage"] = *value
	}
	if value := catsHeaderNonNegativeInt(headers.Get("x-pagination-total")); value != nil {
		pagination["total"] = *value
	} else if value := catsNonNegativeInt(object["total"]); value != nil {
		pagination["total"] = *value
	}
	if value := catsHeaderNonNegativeInt(headers.Get("x-pagination-total-pages")); value != nil {
		pagination["totalPages"] = *value
	} else if value := catsNonNegativeInt(object["total_pages"]); value != nil {
		pagination["totalPages"] = *value
	} else if value := catsNonNegativeInt(object["totalPages"]); value != nil {
		pagination["totalPages"] = *value
	}

	return pagination
}

func catsHeaderPositiveInt(value string) *int {
	parsed, ok := catsParseInt(value)
	if !ok || parsed <= 0 {
		return nil
	}

	return &parsed
}

func catsHeaderNonNegativeInt(value string) *int {
	parsed, ok := catsParseInt(value)
	if !ok || parsed < 0 {
		return nil
	}

	return &parsed
}

func catsPositiveInt(value any) *int {
	parsed, ok := catsNumber(value)
	if !ok || parsed <= 0 {
		return nil
	}

	return &parsed
}

func catsNonNegativeInt(value any) *int {
	parsed, ok := catsNumber(value)
	if !ok || parsed < 0 {
		return nil
	}

	return &parsed
}

func catsParseInt(value string) (int, bool) {
	if strings.TrimSpace(value) == "" {
		return 0, false
	}
	parsed, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return 0, false
	}

	return parsed, true
}

func catsNumber(value any) (int, bool) {
	switch typed := value.(type) {
	case int:
		return typed, true
	case float64:
		if typed == float64(int(typed)) {
			return int(typed), true
		}
	case json.Number:
		if parsed, err := typed.Int64(); err == nil {
			return int(parsed), true
		}
	case string:
		return catsParseInt(typed)
	}

	return 0, false
}
