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

const kernelBaseURL = "https://api.onkernel.com"

// kernelExecutor implements the Kernel browser session actions.
type kernelExecutor struct {
	client  *http.Client
	baseURL string
}

func NewKernelExecutor() *kernelExecutor {
	return &kernelExecutor{client: http.DefaultClient, baseURL: kernelBaseURL}
}

func (e *kernelExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Kernel", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var method, path string
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "kernel.list_browser_sessions":
		method, path = http.MethodGet, "/browsers"
		if status := providers.ProviderOptionalString(req.Input, "status"); status != "" {
			if status != "active" && status != "deleted" && status != "all" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "status must be active, deleted or all.")
			}
			query.Set("status", status)
		}
		if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			if limit < 1 || limit > 100 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 100.")
			}
			query.Set("limit", strconv.Itoa(limit))
		}
		if offset, ok, err := providers.ProviderOptionalInt(req.Input, "offset"); err != nil {
			return nil, err
		} else if ok {
			if offset < 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "offset must be non-negative.")
			}
			query.Set("offset", strconv.Itoa(offset))
		}
		if text := providers.ProviderOptionalString(req.Input, "query"); text != "" {
			query.Set("query", text)
		}
		if tags, ok := req.Input["tags"].(map[string]any); ok {
			for key, value := range tags {
				if text, ok := value.(string); ok {
					query.Set("tags["+key+"]", text)
				}
			}
		}
	case "kernel.create_browser_session":
		method, path = http.MethodPost, "/browsers"
		if seconds, ok, err := providers.ProviderOptionalInt(req.Input, "timeout_seconds"); err != nil {
			return nil, err
		} else if ok && (seconds < 10 || seconds > 259200) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "timeout_seconds must be between 10 and 259200.")
		}
		body = kernelBody(req.Input)
	case "kernel.get_browser_session":
		id, err := providers.ProviderInputString(req.Input, "id_or_name")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/browsers/"+providers.JSEncode(id)
		if deleted, ok, err := kernelOptionalBool(req.Input, "include_deleted"); err != nil {
			return nil, err
		} else if ok {
			query.Set("include_deleted", strconv.FormatBool(deleted))
		}
	case "kernel.update_browser_session":
		id, err := providers.ProviderInputString(req.Input, "id_or_name")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPatch, "/browsers/"+providers.JSEncode(id)
		payload := kernelBody(req.Input)
		delete(payload, "id_or_name")
		body = payload
	case "kernel.delete_browser_session":
		method, path = http.MethodDelete, "/browsers"
		if id := providers.ProviderOptionalString(req.Input, "id_or_name"); id != "" {
			path += "/" + providers.JSEncode(id)
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	var header http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:         method,
		URL:            target,
		Body:           body,
		Headers:        map[string]string{auth.HeaderName: auth.HeaderValue, "Accept": "application/json"},
		ResponseHeader: &header,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, kernelStatusError(raw, status, secret)
	}
	if method == http.MethodDelete {
		return map[string]any{"deleted": true}, nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if req.ActionID == "kernel.list_browser_sessions" {
		return map[string]any{
			"browser_sessions": payload,
			"pagination": map[string]any{
				"limit":       kernelHeaderInt(header, "x-limit"),
				"offset":      kernelHeaderInt(header, "x-offset"),
				"has_more":    header.Get("x-has-more") == "true",
				"next_offset": kernelHeaderInt(header, "x-next-offset"),
			},
		}, nil
	}

	return map[string]any{"browser_session": payload}, nil
}

func kernelBody(input map[string]any) map[string]any {
	body := make(map[string]any, len(input))
	for key, value := range input {
		if value != nil {
			body[key] = value
		}
	}

	return body
}

func kernelOptionalBool(input map[string]any, name string) (bool, bool, error) {
	switch typed := input[name].(type) {
	case nil:
		return false, false, nil
	case bool:
		return typed, true, nil
	default:
		return false, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", name)
	}
}

func kernelHeaderInt(header http.Header, name string) int {
	value := header.Get(name)
	if value == "" {
		return 0
	}
	parsed, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return 0
	}

	return parsed
}

func kernelStatusError(raw []byte, status int, secret string) error {
	message := kernelExtractMessage(raw)
	if message == "" {
		message = "Kernel request failed with HTTP " + strconv.Itoa(status)
	}

	return providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
}

func kernelExtractMessage(raw []byte) string {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return ""
	}
	return kernelMessageValue(value)
}

func kernelMessageValue(value any) string {
	object, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"message", "error"} {
		if text, _ := object[field].(string); text != "" {
			return text
		}
	}
	if details, ok := object["details"].([]any); ok {
		for _, item := range details {
			if text := kernelMessageValue(item); text != "" {
				return text
			}
		}
	}
	for _, field := range []string{"details", "inner_error"} {
		if text := kernelMessageValue(object[field]); text != "" {
			return text
		}
	}

	return ""
}
