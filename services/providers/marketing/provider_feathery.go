package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const featheryDefaultBaseURL = "https://api.feathery.io"

type featheryExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFeatheryExecutor() *featheryExecutor {
	return &featheryExecutor{client: http.DefaultClient, baseURL: featheryDefaultBaseURL}
}

func (e *featheryExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Feathery", providers.APIKeyHeader("Authorization", "Token "))
	if err != nil {
		return nil, err
	}

	method, path, key := "", "", ""
	query := url.Values{}
	var body any
	deletePayload := ""

	switch req.ActionID {
	case "feathery.get_account_info":
		method, path, key = http.MethodGet, "/api/account/", "account"
	case "feathery.list_forms":
		method, path, key = http.MethodGet, "/api/form/", "forms"
		if tags, ok := req.Input["tags"].([]any); ok {
			for _, item := range tags {
				tag, ok := item.(string)
				if !ok || strings.TrimSpace(tag) == "" {
					return nil, contract.Errorf(contract.ErrInvalidInput, "tags must contain non-empty strings.")
				}
				query.Add("tags", tag)
			}
		}
	case "feathery.get_form_schema":
		id, err := providers.ProviderInputString(req.Input, "form_id")
		if err != nil {
			return nil, err
		}
		method, path, key = http.MethodGet, "/api/form/"+providers.JSEncode(id)+"/schema/", "schema"
	case "feathery.create_or_update_form_submissions":
		id, err := providers.ProviderInputString(req.Input, "form_id")
		if err != nil {
			return nil, err
		}
		submissions, ok := req.Input["submissions"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "submissions must be an array.")
		}
		method, path, key = http.MethodPost, "/api/form/"+providers.JSEncode(id)+"/submission/", "result"
		body = map[string]any{"submissions": submissions}
	case "feathery.list_hidden_fields":
		method, path, key = http.MethodGet, "/api/field/hidden/", "hiddenFields"
	case "feathery.create_hidden_field":
		id, err := providers.ProviderInputString(req.Input, "field_id")
		if err != nil {
			return nil, err
		}
		method, path, key = http.MethodPost, "/api/field/hidden/", "hiddenField"
		body = map[string]any{"field_id": id}
	case "feathery.edit_hidden_field":
		id, err := providers.ProviderInputString(req.Input, "field_id")
		if err != nil {
			return nil, err
		}
		newID, err := providers.ProviderInputString(req.Input, "new_field_id")
		if err != nil {
			return nil, err
		}
		method, path, key = http.MethodPatch, "/api/field/hidden/"+providers.JSEncode(id)+"/", "hiddenField"
		body = map[string]any{"field_id": newID}
	case "feathery.delete_hidden_field":
		id, err := providers.ProviderInputString(req.Input, "field_id")
		if err != nil {
			return nil, err
		}
		method, path, deletePayload = http.MethodDelete, "/api/field/hidden/"+providers.JSEncode(id)+"/", "field_id"
	case "feathery.list_users":
		method, path, key = http.MethodGet, "/api/user/", "users"
		for _, field := range []string{"created_after", "created_before", "filter_field_id", "filter_field_value"} {
			if value := providers.ProviderOptionalString(req.Input, field); value != "" {
				query.Set(field, value)
			}
		}
		if query.Get("filter_field_id") != "" && query.Get("filter_field_value") == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "filter_field_value is required when filter_field_id is provided.")
		}
	case "feathery.get_user_data":
		method, path, key = http.MethodGet, "/api/user/field/", "fields"
		if id := providers.ProviderOptionalString(req.Input, "id"); id != "" {
			query.Set("id", id)
		}
	case "feathery.get_user_session":
		id, err := providers.ProviderInputString(req.Input, "user_id")
		if err != nil {
			return nil, err
		}
		method, path, key = http.MethodGet, "/api/user/"+providers.JSEncode(id)+"/session/", "session"
	case "feathery.create_or_fetch_user":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		method, path, key = http.MethodPost, "/api/user/", "user"
		body = map[string]any{"id": id}
	case "feathery.delete_user":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		method, path, deletePayload = http.MethodDelete, "/api/user/"+providers.JSEncode(id)+"/", "id"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
		Body:    body,
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(featheryErrorMessage(value), secret))
	}

	if deletePayload != "" {
		return map[string]any{
			"deleted":     true,
			deletePayload: providers.ProviderOptionalString(req.Input, deletePayload),
			"raw":         value,
		}, nil
	}
	if key == "forms" || key == "users" || key == "fields" || key == "hiddenFields" {
		return map[string]any{key: featheryArrayPayload(value)}, nil
	}
	return map[string]any{key: featheryRecordPayload(value)}, nil
}

func featheryArrayPayload(value any) []any {
	if items, ok := value.([]any); ok {
		return items
	}
	record, ok := value.(map[string]any)
	if !ok {
		return []any{}
	}
	for _, key := range []string{"data", "results", "forms", "users", "fields", "hidden_fields"} {
		if items, ok := record[key].([]any); ok {
			return items
		}
	}

	return []any{}
}

func featheryRecordPayload(value any) any {
	if record, ok := value.(map[string]any); ok {
		return record
	}

	return map[string]any{}
}

func featheryErrorMessage(value any) string {
	switch payload := value.(type) {
	case string:
		return strings.TrimSpace(payload)
	case map[string]any:
		for _, key := range []string{"error", "detail", "message"} {
			if message, ok := payload[key].(string); ok && strings.TrimSpace(message) != "" {
				return strings.TrimSpace(message)
			}
		}
		if errors, ok := payload["errors"].([]any); ok {
			for _, item := range errors {
				if message, ok := item.(string); ok && strings.TrimSpace(message) != "" {
					return strings.TrimSpace(message)
				}
			}
		}
	}

	return ""
}
