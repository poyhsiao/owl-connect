package providers

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
)

// JSONAPIRequest describes one JSON-over-HTTP provider call before auth is injected.
type JSONAPIRequest struct {
	Method                 string
	BaseURL                string
	Path                   string
	Query                  url.Values
	Body                   map[string]any
	Headers                map[string]string
	ErrorMessageFields     []string
	NotFoundAsInvalidInput bool
}

// DoJSONAPIRequest injects a resolved API key, performs one bounded JSON call,
// and maps non-2xx responses onto /v1 error codes with the credential redacted.
func DoJSONAPIRequest(ctx context.Context, client *http.Client, auth APIKeyAuth, secret, label string, call JSONAPIRequest) (any, error) {
	query := url.Values{}
	for key, values := range call.Query {
		query[key] = append([]string(nil), values...)
	}
	if auth.QueryName != "" {
		query.Set(auth.QueryName, auth.QueryValue)
	}

	var body any
	if call.Body != nil {
		fields := make(map[string]any, len(call.Body)+1)
		for key, value := range call.Body {
			fields[key] = value
		}
		if auth.BodyName != "" && auth.FormBody {
			query.Set(auth.BodyName, auth.BodyValue)
		} else if auth.BodyName != "" {
			fields[auth.BodyName] = auth.BodyValue
		}
		body = fields
	} else if auth.BodyName != "" && auth.FormBody {
		query.Set(auth.BodyName, auth.BodyValue)
	} else if auth.BodyName != "" {
		body = map[string]any{auth.BodyName: auth.BodyValue}
	}

	target := strings.TrimRight(call.BaseURL, "/") + "/" + strings.TrimLeft(call.Path, "/")
	if len(query) > 0 {
		target += "?" + query.Encode()
	}

	headers := map[string]string{}
	for key, value := range call.Headers {
		headers[key] = value
	}
	if auth.HeaderName != "" {
		headers[auth.HeaderName] = auth.HeaderValue
	}

	raw, status, err := DoProviderCall(ctx, client, ProviderCall{
		Method:  call.Method,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, ProviderRedactError(err, secret)
	}

	payload, parseErr := ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := ProviderRedactKey(JSONAPIErrorMessage(payload, status, label, call.ErrorMessageFields), secret)
		if status == http.StatusNotFound && call.NotFoundAsInvalidInput {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}

		return nil, ProviderStatusError(status, message)
	}
	if parseErr != nil {
		return nil, ProviderRedactError(parseErr, secret)
	}

	return payload, nil
}

// JSONAPIErrorMessage extracts a provider error message from common JSON payload shapes.
func JSONAPIErrorMessage(payload any, status int, label string, fields []string) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return fmt.Sprintf("%s request failed with HTTP %d.", label, status)
	}
	if len(fields) == 0 {
		fields = []string{"message", "error", "errorMessage", "detail", "errmsg"}
	}
	containers := []map[string]any{record}
	if nested, ok := record["status"].(map[string]any); ok {
		containers = append(containers, nested)
	}
	for _, container := range containers {
		for _, field := range fields {
			if value, ok := container[field].(string); ok && strings.TrimSpace(value) != "" {
				return strings.TrimSpace(value)
			}
			if nested, ok := container[field].(map[string]any); ok {
				for _, inner := range []string{"message", "error", "detail"} {
					if value, ok := nested[inner].(string); ok && strings.TrimSpace(value) != "" {
						return strings.TrimSpace(value)
					}
				}
			}
			if entries, ok := container[field].([]any); ok {
				messages := make([]string, 0, len(entries))
				for _, entry := range entries {
					if item, ok := entry.(map[string]any); ok {
						if value, ok := item["msg"].(string); ok && strings.TrimSpace(value) != "" {
							messages = append(messages, strings.TrimSpace(value))
						}
					}
				}
				if len(messages) > 0 {
					return strings.Join(messages, "; ")
				}
			}
		}
	}

	return fmt.Sprintf("%s request failed with HTTP %d.", label, status)
}
