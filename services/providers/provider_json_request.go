package providers

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

// ProviderRequestJSON performs one HTTP call, decodes its JSON response and maps
// non-2xx statuses onto the /v1 error contract. secret is scrubbed from any
// error text before it is returned to the caller.
func ProviderRequestJSON(ctx context.Context, client *http.Client, call ProviderCall, secret string) (any, error) {
	raw, status, err := DoProviderCall(ctx, client, call)
	if err != nil {
		return nil, ProviderRedactError(err, secret)
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		message := ProviderErrorDetail(raw, status)
		return nil, ProviderRedactError(ProviderStatusError(status, message), secret)
	}
	value, err := ProviderJSONValue(raw)
	if err != nil {
		return nil, ProviderRedactError(err, secret)
	}

	return value, nil
}

// ProviderErrorDetail extracts a human-readable message from an upstream error
// payload without echoing a whole response body verbatim.
func ProviderErrorDetail(raw []byte, status int) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return ""
	}
	var object map[string]any
	if err := json.Unmarshal(raw, &object); err == nil {
		for _, key := range []string{"message", "error", "error_message", "detail", "error_description", "description", "reason"} {
			if text, ok := object[key].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
		if nested, ok := object["error"].(map[string]any); ok {
			for _, key := range []string{"message", "detail", "code"} {
				if text, ok := nested[key].(string); ok && strings.TrimSpace(text) != "" {
					return strings.TrimSpace(text)
				}
			}
		}
	}
	if len(trimmed) > 300 {
		trimmed = trimmed[:300] + "..."
	}
	if status >= http.StatusBadRequest {
		return "Provider request failed: " + trimmed
	}

	return trimmed
}
