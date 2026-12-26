package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const nangoAPIBaseURL = "https://api.nango.dev"

var nangoActionNames = map[string]bool{
	"nango.delete_connection":       true,
	"nango.get_connection":          true,
	"nango.get_integration":         true,
	"nango.get_provider":            true,
	"nango.list_connections":        true,
	"nango.list_integrations":       true,
	"nango.list_providers":          true,
	"nango.patch_connection_tags":   true,
	"nango.set_connection_metadata": true,
}

type nangoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNangoExecutor() *nangoExecutor {
	return &nangoExecutor{client: http.DefaultClient, baseURL: nangoAPIBaseURL}
}

func (e *nangoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !nangoActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Nango", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	method, path, query, body, err := nangoRequestSpec(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"authorization": auth.HeaderValue},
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
		message := nangoErrorMessage(payload, status)
		return nil, providers.ProviderRedactError(
			providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret)), secret)
	}
	if record, ok := payload.(map[string]any); ok {
		return record, nil
	}
	return nil, providers.ProviderRedactError(
		contract.Errorf(contract.ErrProviderRequest, "Nango response must be a JSON object."), secret)
}

func nangoRequestSpec(action string, input map[string]any) (method, path string, query url.Values, body any, err error) {
	query = url.Values{}
	switch action {
	case "nango.list_providers":
		return http.MethodGet, "/providers", query, nil, nil
	case "nango.get_provider":
		provider, err := providers.ProviderInputString(input, "provider")
		if err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodGet, "/providers/" + providers.JSEncode(provider), query, nil, nil
	case "nango.list_integrations":
		return http.MethodGet, "/integrations", query, nil, nil
	case "nango.get_integration":
		key, err := providers.ProviderInputString(input, "uniqueKey")
		if err != nil {
			return "", "", nil, nil, err
		}
		if err := nangoAppendStringArray(query, "include", input["include"]); err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodGet, "/integrations/" + providers.JSEncode(key), query, nil, nil
	case "nango.list_connections":
		if value := providers.ProviderOptionalString(input, "connectionId"); value != "" {
			query.Set("connectionId", value)
		}
		if value := providers.ProviderOptionalString(input, "search"); value != "" {
			query.Set("search", value)
		}
		if err := nangoAppendStringMap(query, "tags", input["tags"]); err != nil {
			return "", "", nil, nil, err
		}
		for _, field := range []string{"limit", "page"} {
			if n, ok, err := providers.ProviderOptionalInt(input, field); err != nil {
				return "", "", nil, nil, err
			} else if ok {
				query.Set(field, strconv.Itoa(n))
			}
		}
		return http.MethodGet, "/connections", query, nil, nil
	case "nango.get_connection":
		connectionID, err := providers.ProviderInputString(input, "connection_id")
		if err != nil {
			return "", "", nil, nil, err
		}
		providerKey, err := providers.ProviderInputString(input, "provider_config_key")
		if err != nil {
			return "", "", nil, nil, err
		}
		query.Set("provider_config_key", providerKey)
		for _, key := range []string{"force_refresh", "refresh_token", "refresh_github_app_jwt_token"} {
			if value, ok := input[key].(bool); ok {
				query.Set(key, strconv.FormatBool(value))
			} else if input[key] != nil {
				return "", "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", key)
			}
		}
		return http.MethodGet, "/connections/" + providers.JSEncode(connectionID), query, nil, nil
	case "nango.set_connection_metadata":
		providerKey, err := providers.ProviderInputString(input, "provider_config_key")
		if err != nil {
			return "", "", nil, nil, err
		}
		connectionID, err := nangoConnectionIDOrIDs(input["connection_id"])
		if err != nil {
			return "", "", nil, nil, err
		}
		metadata, ok := input["metadata"].(map[string]any)
		if !ok {
			return "", "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "metadata must be an object.")
		}
		return http.MethodPost, "/connections/metadata", query, map[string]any{
			"connection_id": connectionID, "provider_config_key": providerKey, "metadata": metadata,
		}, nil
	case "nango.patch_connection_tags":
		connectionID, err := providers.ProviderInputString(input, "connection_id")
		if err != nil {
			return "", "", nil, nil, err
		}
		providerKey, err := providers.ProviderInputString(input, "provider_config_key")
		if err != nil {
			return "", "", nil, nil, err
		}
		tags, err := nangoStringMap(input["tags"], "tags")
		if err != nil {
			return "", "", nil, nil, err
		}
		query.Set("provider_config_key", providerKey)
		return http.MethodPatch, "/connections/" + providers.JSEncode(connectionID), query, map[string]any{"tags": tags}, nil
	case "nango.delete_connection":
		connectionID, err := providers.ProviderInputString(input, "connection_id")
		if err != nil {
			return "", "", nil, nil, err
		}
		providerKey, err := providers.ProviderInputString(input, "provider_config_key")
		if err != nil {
			return "", "", nil, nil, err
		}
		query.Set("provider_config_key", providerKey)
		return http.MethodDelete, "/connections/" + providers.JSEncode(connectionID), query, nil, nil
	}
	return "", "", nil, nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
}

func nangoAppendStringArray(query url.Values, field string, value any) error {
	if value == nil {
		return nil
	}
	items, ok := value.([]any)
	if !ok {
		return contract.Errorf(contract.ErrInvalidInput, "%s must be an array.", field)
	}
	for i, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s[%d] must be a non-empty string.", field, i)
		}
		query.Add(field, text)
	}
	return nil
}

func nangoAppendStringMap(query url.Values, field string, value any) error {
	if value == nil {
		return nil
	}
	record, err := nangoStringMap(value, field)
	if err != nil {
		return err
	}
	for key, item := range record {
		query.Set(field+"["+key+"]", item)
	}
	return nil
}

func nangoStringMap(value any, field string) (map[string]string, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", field)
	}
	out := make(map[string]string, len(record))
	for key, item := range record {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s.%s must be a non-empty string.", field, key)
		}
		out[key] = text
	}
	return out, nil
}

func nangoConnectionIDOrIDs(value any) (any, error) {
	if items, ok := value.([]any); ok {
		out := make([]string, 0, len(items))
		for i, item := range items {
			text, ok := item.(string)
			if !ok || strings.TrimSpace(text) == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "connection_id[%d] must be a non-empty string.", i)
			}
			out = append(out, text)
		}
		return out, nil
	}
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "connection_id must be a non-empty string.")
	}
	return text, nil
}

func nangoErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	if record, ok := payload.(map[string]any); ok {
		if message, ok := record["message"].(string); ok && strings.TrimSpace(message) != "" {
			return message
		}
		if errorRecord, ok := record["error"].(map[string]any); ok {
			for _, key := range []string{"message", "code"} {
				if message, ok := errorRecord[key].(string); ok && strings.TrimSpace(message) != "" {
					return message
				}
			}
		}
	}
	return "Nango request failed with " + strconv.Itoa(status)
}
