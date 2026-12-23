package devtools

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

const (
	carboneBaseURL        = "https://api.carbone.io"
	carboneDefaultVersion = 5
)

// carboneExecutor implements the Carbone template actions.
type carboneExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCarboneExecutor() *carboneExecutor {
	return &carboneExecutor{client: http.DefaultClient, baseURL: carboneBaseURL}
}

func (e *carboneExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "carbone.list_templates", "carbone.list_template_categories", "carbone.list_template_tags",
		"carbone.update_template_metadata", "carbone.delete_template":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Carbone", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	version := carboneDefaultVersion
	if value, ok, err := providers.ProviderOptionalInt(req.Input, "carboneVersion"); err != nil {
		return nil, err
	} else if ok {
		if value < 4 || value > 5 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "carboneVersion must be between 4 and 5.")
		}
		version = value
	}

	switch req.ActionID {
	case "carbone.list_templates":
		query := url.Values{}
		for _, name := range []string{"id", "versionId", "category", "search", "cursor"} {
			if value := strings.TrimSpace(providers.ProviderOptionalString(req.Input, name)); value != "" {
				query.Set(name, value)
			}
		}
		if value, ok := req.Input["includeVersions"].(bool); ok {
			query.Set("includeVersions", strconv.FormatBool(value))
		}
		if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			if limit < 1 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be at least 1.")
			}
			query.Set("limit", strconv.Itoa(limit))
		}
		payload, err := e.request(ctx, http.MethodGet, "/templates", query, nil, version, auth, secret)
		if err != nil {
			return nil, err
		}
		record := carboneRecord(payload)
		return map[string]any{
			"templates":  carboneObjectArray(carboneFirst(record, "templates", "data", "results")),
			"pagination": carbonePagination(record),
			"raw":        record,
		}, nil
	case "carbone.list_template_categories":
		return e.listStrings(ctx, "/templates/categories", "categories", version, auth, secret)
	case "carbone.list_template_tags":
		return e.listStrings(ctx, "/templates/tags", "tags", version, auth, secret)
	case "carbone.update_template_metadata":
		id, err := providers.ProviderInputString(req.Input, "templateIdOrVersionId")
		if err != nil {
			return nil, err
		}
		metadata, _ := req.Input["metadata"].(map[string]any)
		if metadata == nil {
			metadata = map[string]any{}
		}
		payload, err := e.request(ctx, http.MethodPatch, "/template/"+url.PathEscape(id), nil, metadata, version, auth, secret)
		if err != nil {
			return nil, err
		}
		record := carboneRecord(payload)
		var template any
		if nested, ok := record["template"].(map[string]any); ok {
			template = nested
		} else if nested, ok := record["data"].(map[string]any); ok {
			template = nested
		}
		return map[string]any{
			"success":  carboneSuccess(record),
			"template": template,
			"raw":      record,
		}, nil
	default:
		id, err := providers.ProviderInputString(req.Input, "templateIdOrVersionId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, http.MethodDelete, "/template/"+url.PathEscape(id), nil, nil, version, auth, secret)
		if err != nil {
			return nil, err
		}
		record := carboneRecord(payload)
		return map[string]any{"success": carboneSuccess(record), "raw": record}, nil
	}
}

func (e *carboneExecutor) listStrings(ctx context.Context, path, fieldName string, version int, auth providers.APIKeyAuth, secret string) (any, error) {
	payload, err := e.request(ctx, http.MethodGet, path, nil, nil, version, auth, secret)
	if err != nil {
		return nil, err
	}
	record := carboneRecord(payload)

	return map[string]any{
		fieldName: carboneStringArray(carboneFirst(record, fieldName, "data", "results")),
		"raw":     record,
	}, nil
}

func (e *carboneExecutor) request(ctx context.Context, method, path string, query url.Values, body map[string]any, version int, auth providers.APIKeyAuth, secret string) (any, error) {
	target := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	headers := map[string]string{
		auth.HeaderName:   auth.HeaderValue,
		"carbone-version": strconv.Itoa(version),
		"accept":          "application/json",
	}
	call := providers.ProviderCall{Method: method, URL: target, Headers: headers}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	payload := carbonePayload(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(carboneMapError(status, carboneErrorMessage(payload)), secret)
	}

	return payload, nil
}

func carbonePayload(raw []byte) any {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return map[string]any{}
	}
	var payload any
	if json.Unmarshal(raw, &payload) == nil {
		return payload
	}

	return text
}

func carboneRecord(payload any) map[string]any {
	if record, ok := payload.(map[string]any); ok {
		return record
	}

	return map[string]any{}
}

func carboneFirst(record map[string]any, keys ...string) any {
	for _, key := range keys {
		if value, ok := record[key]; ok && value != nil {
			return value
		}
	}

	return nil
}

func carboneObjectArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			out = append(out, record)
		}
	}

	return out
}

func carboneStringArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}

	return out
}

func carbonePagination(record map[string]any) map[string]any {
	pagination, _ := record["pagination"].(map[string]any)
	cursor := carboneTrimmed(pagination["cursor"])
	if cursor == nil {
		cursor = carboneTrimmed(record["cursor"])
	}
	nextCursor := carboneTrimmed(pagination["nextCursor"])
	if nextCursor == nil {
		nextCursor = carboneTrimmed(record["nextCursor"])
	}
	limit := pagination["limit"]
	if limit == nil {
		limit = record["limit"]
	}
	if _, ok := limit.(float64); !ok {
		limit = nil
	}

	return map[string]any{"cursor": cursor, "nextCursor": nextCursor, "limit": limit}
}

func carboneTrimmed(value any) any {
	if text, ok := value.(string); ok {
		if trimmed := strings.TrimSpace(text); trimmed != "" {
			return trimmed
		}
	}

	return nil
}

func carboneSuccess(record map[string]any) bool {
	if value, ok := record["success"].(bool); ok {
		return value
	}

	return true
}

func carboneErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return "carbone request failed"
	}
	data, _ := record["data"].(map[string]any)
	for _, candidate := range []map[string]any{record, data} {
		for _, key := range []string{"message", "error", "detail", "title"} {
			if text, ok := candidate[key].(string); ok && text != "" {
				return text
			}
		}
	}

	return "carbone request failed"
}

func carboneMapError(status int, message string) error {
	switch {
	case status == http.StatusTooManyRequests:
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	case status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}
