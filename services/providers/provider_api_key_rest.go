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

// APIKeyCall performs one api_key-authenticated provider request and decodes
// its JSON response. Auth is applied to the header or query as resolved by
// ResolveAPIKeySecret, and secret is scrubbed from transport and status errors.
func APIKeyCall(ctx context.Context, client *http.Client, label string, auth APIKeyAuth, secret string, call ProviderCall) (any, error) {
	switch {
	case auth.HeaderName != "":
		if call.Headers == nil {
			call.Headers = map[string]string{}
		}
		call.Headers[auth.HeaderName] = auth.HeaderValue
	case auth.QueryName != "":
		parsed, err := url.Parse(call.URL)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "The %s request URL is invalid.", label)
		}
		query := parsed.Query()
		query.Set(auth.QueryName, auth.QueryValue)
		parsed.RawQuery = query.Encode()
		call.URL = parsed.String()
	}

	raw, status, err := DoProviderCall(ctx, client, call)
	if err != nil {
		return nil, ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := APIKeyErrorMessage(raw, status)
		return nil, ProviderRedactError(ProviderStatusError(status, message), secret)
	}
	value, err := ProviderJSONValue(raw)
	if err != nil {
		return nil, ProviderRedactError(err, secret)
	}

	return value, nil
}

// APIKeyErrorMessage extracts a human-readable error message from an upstream
// error payload without embedding raw secrets.
func APIKeyErrorMessage(raw []byte, status int) string {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return http.StatusText(status)
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return text
	}
	object, ok := value.(map[string]any)
	if !ok {
		return text
	}
	for _, key := range []string{"message", "error_description", "title", "detail", "error"} {
		if message := APIKeyErrorText(object[key]); message != "" {
			return message
		}
	}
	if errors, ok := object["errors"].([]any); ok {
		for _, item := range errors {
			if message := APIKeyErrorText(item); message != "" {
				return message
			}
		}
	}

	return text
}

func APIKeyErrorText(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case map[string]any:
		for _, key := range []string{"message", "error", "description"} {
			if message := APIKeyErrorText(typed[key]); message != "" {
				return message
			}
		}
	}

	return ""
}

// RequiredInt reads a required integer input, accepting both Go ints and JSON
// float64 values that represent exact integers.
func RequiredInt(input map[string]any, name string) (int, error) {
	switch value := input[name].(type) {
	case int:
		return value, nil
	case float64:
		if value == float64(int(value)) {
			return int(value), nil
		}
	}

	return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", name)
}

// RequiredObject reads a required object input.
func RequiredObject(input map[string]any, name string) (map[string]any, error) {
	object, ok := input[name].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", name)
	}

	return object, nil
}

// OptionalObject reads an optional object input; the second result reports
// whether the field was present as an object.
func OptionalObject(input map[string]any, name string) (map[string]any, bool) {
	value, ok := input[name]
	if !ok || value == nil {
		return nil, false
	}
	object, ok := value.(map[string]any)

	return object, ok
}

// OptionalBool reads an optional boolean input.
func OptionalBool(input map[string]any, name string) (bool, bool, error) {
	value, ok := input[name]
	if !ok || value == nil {
		return false, false, nil
	}
	boolean, ok := value.(bool)
	if !ok {
		return false, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", name)
	}

	return boolean, true, nil
}

// OptionalStringSlice reads an optional array of strings from input.
func OptionalStringSlice(input map[string]any, name string) ([]string, bool, error) {
	value, ok := input[name]
	if !ok || value == nil {
		return nil, false, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of strings.", name)
	}
	result := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of strings.", name)
		}
		result = append(result, text)
	}

	return result, true, nil
}

// SetQueryString sets a query parameter when value is non-empty.
func SetQueryString(query url.Values, name, value string) {
	if value != "" {
		query.Set(name, value)
	}
}

// SetQueryInt sets a query parameter from an optional integer input.
func SetQueryInt(query url.Values, input map[string]any, name string) error {
	value, hasValue, err := ProviderOptionalInt(input, name)
	if err != nil {
		return err
	}
	if hasValue {
		query.Set(name, strconv.Itoa(value))
	}

	return nil
}

// SetQueryBool sets a query parameter from an optional boolean input.
func SetQueryBool(query url.Values, input map[string]any, name string) error {
	value, hasValue, err := OptionalBool(input, name)
	if err != nil {
		return err
	}
	if hasValue {
		query.Set(name, strconv.FormatBool(value))
	}

	return nil
}
