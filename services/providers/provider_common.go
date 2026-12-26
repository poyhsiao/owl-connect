package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
)

// ProviderOptionalBool reads an optional boolean input field.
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

// ProviderOptionalObject reads an optional object input field.
func ProviderOptionalObject(input map[string]any, name string) (map[string]any, bool, error) {
	switch value := input[name].(type) {
	case nil:
		return nil, false, nil
	case map[string]any:
		return value, true, nil
	default:
		return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", name)
	}
}

// ProviderOptionalList reads an optional array input field.
func ProviderOptionalList(input map[string]any, name string) ([]any, bool, error) {
	switch value := input[name].(type) {
	case nil:
		return nil, false, nil
	case []any:
		return value, true, nil
	default:
		return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be an array.", name)
	}
}

// ProviderInputStrings reads a required array of non-empty strings.
func ProviderInputStrings(input map[string]any, name string) ([]string, error) {
	items, ok, err := ProviderOptionalList(input, name)
	if err != nil || !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty array of strings.", name)
	}
	values := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must contain only non-empty strings.", name)
		}
		values = append(values, text)
	}

	return values, nil
}

// ProviderOptionalStrings reads an optional array of non-empty strings.
func ProviderOptionalStrings(input map[string]any, name string) ([]string, bool, error) {
	items, ok, err := ProviderOptionalList(input, name)
	if err != nil || !ok {
		return nil, ok, err
	}
	values := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must contain only non-empty strings.", name)
		}
		values = append(values, text)
	}

	return values, true, nil
}

// ProviderErrorMessage extracts a human-readable message from an upstream JSON
// error payload, checking the common error and message fields.
func ProviderErrorMessage(payload any) string {
	switch value := payload.(type) {
	case string:
		return strings.TrimSpace(value)
	case map[string]any:
		for _, key := range []string{"message", "error", "detail", "description", "error_description", "errorDescription", "errmsg"} {
			switch field := value[key].(type) {
			case string:
				if text := strings.TrimSpace(field); text != "" {
					return text
				}
			case map[string]any:
				if nested := ProviderErrorMessage(field); nested != "" {
					return nested
				}
			case []any:
				parts := make([]string, 0, len(field))
				for _, item := range field {
					if text := ProviderErrorMessage(item); text != "" {
						parts = append(parts, text)
					}
				}
				if len(parts) > 0 {
					return strings.Join(parts, "; ")
				}
			}
		}
	}

	return ""
}

// ProviderError maps an upstream status and payload onto the /v1 error code and
// scrubs the credential from the message.
func ProviderError(label, secret string, status int, payload any) error {
	message := ProviderErrorMessage(payload)
	if message == "" {
		message = fmt.Sprintf("%s request failed with HTTP %d.", label, status)
	}

	return ProviderRedactError(ProviderStatusError(status, message), secret)
}

// ProviderCallJSON performs a bounded upstream call, decodes a JSON response,
// and maps non-2xx statuses and transport failures to contract errors with the
// credential redacted.
func ProviderCallJSON(ctx context.Context, client *http.Client, call ProviderCall, label, secret string) (any, error) {
	raw, status, err := DoProviderCall(ctx, client, call)
	if err != nil {
		return nil, ProviderRedactError(err, secret)
	}
	payload, err := ProviderJSONValue(raw)
	if err != nil {
		if status < 200 || status >= 300 {
			return nil, ProviderError(label, secret, status, string(raw))
		}
		return nil, ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, ProviderError(label, secret, status, payload)
	}

	return payload, nil
}

// ProviderURL builds an upstream URL from a base, path and query values.
func ProviderURL(base, path string, query url.Values) string {
	target := strings.TrimRight(base, "/") + path
	if encoded := query.Encode(); encoded != "" {
		if strings.Contains(target, "?") {
			target += "&" + encoded
		} else {
			target += "?" + encoded
		}
	}

	return target
}

// ProviderRequestHeaders merges credential headers with common accept and
// user-agent headers without letting a caller override credential headers.
func ProviderRequestHeaders(auth APIKeyAuth, extra map[string]string) map[string]string {
	headers := map[string]string{
		"accept":     "application/json",
		"user-agent": ProviderUserAgent,
	}
	for name, value := range extra {
		headers[name] = value
	}
	if auth.HeaderName != "" {
		headers[auth.HeaderName] = auth.HeaderValue
	}

	return headers
}

// PinnedProxy is a provider-specific proxy that pins the upstream base URL and
// injects the provider's credential scheme while reusing the shared SSRF checks
// and response redaction.
type PinnedProxy struct {
	Label     string
	BaseURL   string
	Authorize func(apiKey string) (name, value string)
	Headers   func(apiKey string) map[string]string
}

func NewPinnedProxy(label, baseURL string, authorize func(apiKey string) (name, value string)) *PinnedProxy {
	return &PinnedProxy{Label: label, BaseURL: baseURL, Authorize: authorize}
}

func (p *PinnedProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := ProviderAPIKey(req.Credentials, p.Label, true)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.BaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The %s Connection credential is invalid.", p.Label)
	}
	req.Credentials = string(forwarded)

	forward := &HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Authorize:        p.Authorize,
		Headers:          p.Headers,
	}

	return forward.Proxy(ctx, req)
}
