package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"app/models"
	"app/services/contract"
)

// ProviderStringList reads an optional array of strings from input.
func ProviderStringList(input map[string]any, name string) ([]string, bool, error) {
	value, ok := input[name]
	if !ok || value == nil {
		return nil, false, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of strings.", name)
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must contain non-empty strings.", name)
		}
		out = append(out, text)
	}

	return out, true, nil
}

// ProviderObject reads an optional JSON object input field.
func ProviderObject(input map[string]any, name string) (map[string]any, bool, error) {
	value, ok := input[name]
	if !ok || value == nil {
		return nil, false, nil
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", name)
	}

	return object, true, nil
}

// ProviderRequiredInt reads a positive integer required by an action.
func ProviderRequiredInt(input map[string]any, name string) (int, error) {
	value, ok, err := ProviderOptionalInt(input, name)
	if err != nil || !ok || value < 1 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}

	return value, nil
}

// ProviderJSONErrorMessage extracts the first non-empty string error message
// from a JSON provider error payload, checking the given keys in order.
func ProviderJSONErrorMessage(raw []byte, keys ...string) string {
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return ""
	}
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range keys {
		if message, ok := object[key].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
		if nested, ok := object[key].(map[string]any); ok {
			for _, inner := range keys {
				if message, ok := nested[inner].(string); ok && strings.TrimSpace(message) != "" {
					return strings.TrimSpace(message)
				}
			}
		}
	}

	return ""
}

// ProviderStringValue renders a decoded JSON scalar as a string. Providers use
// it when joining or forwarding loosely typed upstream values.
func ProviderStringValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case json.Number:
		return typed.String()
	case bool:
		return strconv.FormatBool(typed)
	default:
		return ""
	}
}

// JSEncode matches encodeURIComponent for URL query values, including the
// characters Go's QueryEscape encodes differently (space and !'()*).
func JSEncode(value string) string {
	var b strings.Builder
	for i := range value {
		c := value[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
			strings.ContainsRune("-_.~!'()*", rune(c)) {
			b.WriteByte(c)
			continue
		}
		fmt.Fprintf(&b, "%%%02X", c)
	}

	return b.String()
}

// TransitUploader stores a generated artifact in transit file storage. The
// root assembles it from the files service so provider executors never reach
// the service locator.
type TransitUploader func(ctx context.Context, token *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error)

// TransitReader loads a workspace-scoped transit file by id. The root
// assembles it from the files service for providers that upload local inputs.
type TransitReader func(ctx context.Context, token *models.RuntimeToken, fileID int64) (*models.FileRecord, []byte, error)

// ProviderStringOrEmpty returns value when it is a string and "" otherwise.
func ProviderStringOrEmpty(value any) string {
	text, _ := value.(string)

	return text
}

// ProviderNullableString keeps a string value and maps everything else to nil.
func ProviderNullableString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

// ProviderNullableNumber keeps a JSON number and maps everything else to nil.
func ProviderNullableNumber(value any) any {
	if number, ok := value.(float64); ok {
		return number
	}

	return nil
}

// ProviderStringListQuery joins a JSON array of non-empty strings with commas.
func ProviderStringListQuery(value any) string {
	items, _ := value.([]any)
	values := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
			values = append(values, strings.TrimSpace(text))
		}
	}

	return strings.Join(values, ",")
}

// ProviderNullableObject keeps an object value and maps everything else to nil.
func ProviderNullableObject(value any) any {
	if object, ok := value.(map[string]any); ok {
		return object
	}

	return nil
}

// ProviderNullableArray keeps an array value and maps everything else to nil.
func ProviderNullableArray(value any) any {
	if items, ok := value.([]any); ok {
		return items
	}

	return nil
}

// ProviderNullableBool keeps a boolean value and maps everything else to nil.
func ProviderNullableBool(value any) any {
	if boolean, ok := value.(bool); ok {
		return boolean
	}

	return nil
}

// ProviderInteger converts a JSON number that is exactly an integer.
func ProviderInteger(value any) (int, bool) {
	switch typed := value.(type) {
	case int:
		return typed, true
	case int64:
		return int(typed), typed == int64(int(typed))
	case float64:
		if typed != float64(int(typed)) {
			return 0, false
		}
		return int(typed), true
	default:
		return 0, false
	}
}
