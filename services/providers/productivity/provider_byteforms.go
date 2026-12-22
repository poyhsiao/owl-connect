package productivity

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const byteformsBaseURL = "https://api.forms.bytesuite.io"

// ByteformsExecutor implements the ByteForms form and response reads.
type ByteformsExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewByteformsExecutor() *ByteformsExecutor {
	return &ByteformsExecutor{}
}

func (e *ByteformsExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return byteformsBaseURL
}

func (e *ByteformsExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *ByteformsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "byteforms.list_forms", "byteforms.get_form", "byteforms.list_form_responses":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "ByteForms", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "byteforms.list_forms":
		payload, err := e.request(ctx, auth, "/api/form")
		if err != nil {
			return nil, err
		}

		return map[string]any{"forms": byteformsArray(payload["data"])}, nil
	case "byteforms.get_form":
		formID, err := providers.ProviderInputString(req.Input, "formId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, "/api/form/"+url.PathEscape(strings.TrimSpace(formID)))
		if err != nil {
			return nil, err
		}

		return map[string]any{"form": byteformsObject(payload["data"])}, nil
	default:
		return e.listFormResponses(ctx, auth, req.Input)
	}
}

func (e *ByteformsExecutor) listFormResponses(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	formID, err := providers.ProviderInputString(input, "formId")
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	for _, name := range []string{"order", "query", "after", "before"} {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			query.Set(name, value)
		}
	}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return nil, err
	} else if ok {
		query.Set("limit", strconv.Itoa(limit))
	}
	if query.Has("after") && query.Has("before") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Provide either 'after' or 'before', not both")
	}

	path := "/api/form/responses/" + url.PathEscape(strings.TrimSpace(formID))
	if encoded := query.Encode(); encoded != "" {
		path += "?" + encoded
	}
	payload, err := e.request(ctx, auth, path)
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"count":     byteformsCount(payload["count"]),
		"cursor":    byteformsCursor(payload["cursor"]),
		"responses": byteformsArray(payload["data"]),
	}, nil
}

func (e *ByteformsExecutor) request(ctx context.Context, auth providers.APIKeyAuth, path string) (map[string]any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     e.baseURL() + path,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, byteformsErrorMessage(raw, status))
	}

	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "invalid ByteForms response")
	}

	return payload, nil
}

func byteformsErrorMessage(raw []byte, status int) string {
	if text := string(raw); text != "" {
		var payload map[string]any
		if err := json.Unmarshal(raw, &payload); err == nil {
			for _, field := range []string{"message", "status"} {
				if message, ok := payload[field].(string); ok && message != "" {
					return message
				}
			}
		}

		return text
	}

	return fmt.Sprintf("byteforms request failed with %d", status)
}

func byteformsArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}

	return items
}

func byteformsObject(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return map[string]any{}
	}

	return record
}

func byteformsCount(value any) int {
	switch number := value.(type) {
	case float64:
		if number == float64(int(number)) {
			return int(number)
		}
	case int:
		return number
	}

	return 0
}

func byteformsCursor(value any) map[string]any {
	record, _ := value.(map[string]any)
	cursor := map[string]any{"after": nil, "before": nil}
	for _, field := range []string{"after", "before"} {
		if text, ok := record[field].(string); ok {
			cursor[field] = text
		}
	}

	return cursor
}
