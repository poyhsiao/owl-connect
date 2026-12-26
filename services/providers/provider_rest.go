package providers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
)

// ProviderCompactMap removes nil entries so optional inputs are omitted rather
// than sent as explicit JSON nulls.
func ProviderCompactMap(values map[string]any) map[string]any {
	result := make(map[string]any, len(values))
	for key, value := range values {
		if value != nil {
			result[key] = value
		}
	}

	return result
}

// ProviderPickMap copies only the listed keys that are present and non-nil.
func ProviderPickMap(input map[string]any, keys ...string) map[string]any {
	result := make(map[string]any, len(keys))
	for _, key := range keys {
		if value := input[key]; value != nil {
			result[key] = value
		}
	}

	return result
}

// ProviderPositiveInt validates a required positive integer input.
func ProviderPositiveInt(input map[string]any, name string) (int, error) {
	value, ok, err := ProviderOptionalInt(input, name)
	if err != nil {
		return 0, err
	}
	if !ok || value <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}

	return value, nil
}

// ProviderOptionalBool validates an optional boolean input.
func ProviderOptionalBool(input map[string]any, name string) (bool, bool, error) {
	switch value := input[name].(type) {
	case nil:
		return false, false, nil
	case bool:
		return value, true, nil
	default:
		return false, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", name)
	}
}

// ProviderStringSlice converts an array input into strings.
func ProviderStringSlice(value any, name string) ([]string, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of strings.", name)
	}
	result := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of strings.", name)
		}
		result = append(result, text)
	}

	return result, nil
}

// ProviderJSONArray decodes a JSON array response.
func ProviderJSONArray(raw []byte, label string) ([]any, error) {
	value, err := ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s was not a JSON array.", label)
	}

	return items, nil
}

// ProviderRESTError maps an upstream non-2xx response onto the /v1 error
// contract, extracting a provider message and redacting any credential secret.
func ProviderRESTError(label string, status int, raw []byte, secret string, notFoundAsInvalidInput bool) error {
	if status == 0 {
		status = http.StatusBadGateway
	}
	message := ProviderRESTMessage(raw)
	if message == "" {
		message = label + " request failed with " + http.StatusText(status)
	}
	message = ProviderRedactKey(message, secret)
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity ||
		(status == http.StatusNotFound && notFoundAsInvalidInput) {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return ProviderStatusError(status, message)
}

// ProviderRESTMessage extracts the most useful human-readable message from a
// JSON error payload across the common upstream error shapes.
func ProviderRESTMessage(raw []byte) string {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return ""
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		if len(text) > 300 {
			text = text[:300]
		}
		return text
	}
	return providerRESTMessageValue(value, 0)
}

func providerRESTMessageValue(value any, depth int) string {
	if depth > 3 {
		return ""
	}
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case map[string]any:
		for _, key := range []string{
			"message", "error", "ErrorMessage", "ErrorInfo", "error_msg", "detail", "title", "info", "description",
		} {
			entry, ok := typed[key]
			if !ok || entry == nil {
				continue
			}
			if message := providerRESTMessageValue(entry, depth+1); message != "" {
				return message
			}
		}
		if errorsList, ok := typed["errors"].(map[string]any); ok {
			for _, entry := range errorsList {
				if message := providerRESTMessageValue(entry, depth+1); message != "" {
					return message
				}
			}
		}
	}

	return ""
}

// ProviderRESTCall performs one request and maps non-2xx responses through
// ProviderRESTError, redacting a credential secret from both transport errors
// and provider error payloads.
func ProviderRESTCall(
	ctx context.Context,
	client *http.Client,
	call ProviderCall,
	label string,
	secret string,
	notFoundAsInvalidInput bool,
) ([]byte, int, error) {
	raw, status, err := DoProviderCall(ctx, client, call)
	if err != nil {
		return nil, status, ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, status, ProviderRESTError(label, status, raw, secret, notFoundAsInvalidInput)
	}

	return raw, status, nil
}

// ProviderQueryString renders a scalar input as a query value, including Go
// integers passed by tests and direct Go callers.
func ProviderQueryString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	default:
		return ProviderStringValue(value)
	}
}

// ProviderQuery builds URL values from string keys and optional repeated array
// keys, dropping nil values.
func ProviderQuery(input map[string]any, scalarKeys []string, arrayKeys map[string]string) url.Values {
	query := url.Values{}
	for _, key := range scalarKeys {
		if value := input[key]; value != nil {
			query.Set(key, ProviderQueryString(value))
		}
	}
	for inputKey, queryKey := range arrayKeys {
		items, ok := input[inputKey].([]any)
		if !ok {
			continue
		}
		for _, item := range items {
			if text := ProviderQueryString(item); text != "" {
				query.Add(queryKey, text)
			}
		}
	}

	return query
}
