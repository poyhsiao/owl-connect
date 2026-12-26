package providers

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"app/models"
)

// ProviderStringValue renders a decoded JSON scalar as a string. Providers use
// it when joining or forwarding loosely typed upstream values.
func ProviderStringValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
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
	number, ok := value.(float64)
	if !ok || number != float64(int(number)) {
		return 0, false
	}

	return int(number), true
}
