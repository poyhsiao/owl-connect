package productivity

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

const gemBaseURL = "https://api.gem.com"

type gemExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGemExecutor() *gemExecutor {
	return &gemExecutor{client: http.DefaultClient, baseURL: gemBaseURL}
}

func (e *gemExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ResolveAPIKey(req.Credentials, "Gem", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	secret := apiKey.HeaderValue
	query := url.Values{}
	var path, property string
	isList := false
	switch req.ActionID {
	case "gem.list_users":
		path, property, isList = "/v0/users", "users", true
		gemSetString(query, req.Input, "email")
		gemPagination(query, req.Input)
		if err := gemValidateInput(req.Input); err != nil {
			return nil, err
		}
	case "gem.list_candidates":
		path, property, isList = "/v0/candidates", "candidates", true
		gemCreatedRange(query, req.Input)
		gemSetString(query, req.Input, "created_by", "email", "linked_in_handle")
		gemSetInt(query, req.Input, "updated_after", "updated_before")
		if ids, ok := req.Input["candidate_ids"].([]any); ok {
			parts := make([]string, 0, len(ids))
			for _, id := range ids {
				parts = append(parts, providers.ProviderStringValue(id))
			}
			query.Set("candidate_ids", strings.Join(parts, ","))
		}
		gemPagination(query, req.Input)
		if err := gemValidateInput(req.Input); err != nil {
			return nil, err
		}
	case "gem.get_candidate":
		id, err := providers.ProviderInputString(req.Input, "candidate_id")
		if err != nil {
			return nil, err
		}
		path, property = "/v0/candidates/"+providers.JSEncode(id), "candidate"
	case "gem.list_projects":
		path, property, isList = "/v0/projects", "projects", true
		gemCreatedRange(query, req.Input)
		gemSetString(query, req.Input, "user_id", "readable_by", "writable_by")
		gemSetBool(query, req.Input, "is_archived")
		gemPagination(query, req.Input)
		if err := gemValidateInput(req.Input); err != nil {
			return nil, err
		}
	case "gem.get_project":
		id, err := providers.ProviderInputString(req.Input, "project_id")
		if err != nil {
			return nil, err
		}
		path, property = "/v0/projects/"+providers.JSEncode(id), "project"
	case "gem.list_project_candidates":
		id, err := providers.ProviderInputString(req.Input, "project_id")
		if err != nil {
			return nil, err
		}
		path, property, isList = "/v0/projects/"+providers.JSEncode(id)+"/candidates", "project_candidates", true
		gemSetInt(query, req.Input, "added_after", "added_before")
		gemSetString(query, req.Input, "sort")
		gemPagination(query, req.Input)
		if err := gemValidateInput(req.Input); err != nil {
			return nil, err
		}
	case "gem.list_sequences":
		path, property, isList = "/v0/sequences", "sequences", true
		gemCreatedRange(query, req.Input)
		gemSetString(query, req.Input, "user_id")
		gemPagination(query, req.Input)
		if err := gemValidateInput(req.Input); err != nil {
			return nil, err
		}
	case "gem.get_sequence":
		id, err := providers.ProviderInputString(req.Input, "sequence_id")
		if err != nil {
			return nil, err
		}
		path, property = "/v0/sequences/"+providers.JSEncode(id), "sequence"
	case "gem.list_custom_fields":
		path, property, isList = "/v0/custom_fields", "custom_fields", true
		gemCreatedRange(query, req.Input)
		gemSetString(query, req.Input, "project_id", "scope", "name")
		gemSetBool(query, req.Input, "is_hidden")
		gemPagination(query, req.Input)
		if err := gemValidateInput(req.Input); err != nil {
			return nil, err
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %q is not supported by gem.", req.ActionID)
	}
	requestURL := e.baseURL + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	var header http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: requestURL,
		Headers:        map[string]string{"accept": "application/json", "x-api-key": secret},
		ResponseHeader: &header,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(gemError(status, payload), secret)
	}
	if isList {
		items, ok := payload.([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Gem list response must be an array.")
		}
		normalized := make([]any, 0, len(items))
		for _, item := range items {
			object, ok := item.(map[string]any)
			if !ok {
				return nil, providers.ProviderStatusError(http.StatusBadGateway, "Gem list item must be an object.")
			}
			normalized = append(normalized, object)
		}
		out := map[string]any{property: normalized}
		if pagination := header.Get("x-pagination"); pagination != "" {
			var parsed any
			if err := json.Unmarshal([]byte(pagination), &parsed); err != nil {
				return nil, providers.ProviderStatusError(http.StatusBadGateway, "Gem X-Pagination header is invalid JSON.")
			}
			if object, ok := parsed.(map[string]any); ok {
				out["pagination"] = object
			}
		}
		return out, nil
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Gem object response must be an object.")
	}
	return map[string]any{property: object}, nil
}

func gemValidateInput(input map[string]any) error {
	for _, key := range []string{"page", "page_size", "created_after", "created_before", "updated_after", "updated_before", "added_after", "added_before"} {
		if _, _, err := providers.ProviderOptionalInt(input, key); err != nil {
			return err
		}
	}
	return nil
}

func gemSetString(query url.Values, input map[string]any, keys ...string) {
	for _, key := range keys {
		if value := providers.ProviderOptionalString(input, key); value != "" {
			query.Set(key, value)
		}
	}
}

func gemSetInt(query url.Values, input map[string]any, keys ...string) {
	for _, key := range keys {
		if value, ok, err := providers.ProviderOptionalInt(input, key); err == nil && ok {
			query.Set(key, strconv.Itoa(value))
		}
	}
}

func gemSetBool(query url.Values, input map[string]any, keys ...string) {
	for _, key := range keys {
		if value, ok := input[key].(bool); ok {
			query.Set(key, strconv.FormatBool(value))
		}
	}
}

func gemCreatedRange(query url.Values, input map[string]any) {
	gemSetInt(query, input, "created_after", "created_before")
	gemSetString(query, input, "sort")
}

func gemPagination(query url.Values, input map[string]any) {
	gemSetInt(query, input, "page", "page_size")
}

func gemError(status int, payload any) error {
	message := "Gem request failed"
	switch typed := payload.(type) {
	case string:
		if typed != "" {
			message = typed
		}
	case map[string]any:
		if text, ok := typed["message"].(string); ok && text != "" {
			message = text
		} else if text, ok := typed["status"].(string); ok && text != "" {
			message = text
		}
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	}
	return providers.ProviderStatusError(status, message)
}
