package devtools

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	cronitorDefaultBaseURL = "https://cronitor.io/api"
	cronitorAPIVersion     = "2025-11-28"
)

type cronitorExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCronitorExecutor() *cronitorExecutor {
	return &cronitorExecutor{client: http.DefaultClient, baseURL: cronitorDefaultBaseURL}
}

func (e *cronitorExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	method := http.MethodGet
	path := "/monitors"
	body := map[string]any{}
	switch req.ActionID {
	case "cronitor.list_monitors":
	case "cronitor.get_monitor", "cronitor.delete_monitor":
		key, err := providers.ProviderInputString(req.Input, "key")
		if err != nil {
			return nil, err
		}
		if key == "." || key == ".." {
			return nil, contract.Errorf(contract.ErrInvalidInput, "key cannot be a dot segment.")
		}
		path += "/" + providers.JSEncode(key)
		if req.ActionID == "cronitor.delete_monitor" {
			method = http.MethodDelete
		}
	case "cronitor.create_monitor", "cronitor.update_monitor":
		key, err := providers.ProviderInputString(req.Input, "key")
		if err != nil {
			return nil, err
		}
		method = http.MethodPost
		if req.ActionID == "cronitor.create_monitor" {
			monitorType, err := providers.ProviderInputString(req.Input, "type")
			if err != nil {
				return nil, err
			}
			if !cronitorOneOf(monitorType, "job", "check", "heartbeat", "site") {
				return nil, contract.Errorf(contract.ErrInvalidInput, "type must be job, check, heartbeat or site.")
			}
			body["type"] = monitorType
			body["key"] = key
		} else {
			path += "/" + providers.JSEncode(key)
		}
		for _, field := range []string{
			"name", "schedules", "timezone", "assertions", "notify", "note",
			"platform", "group", "request", "grace_seconds", "failure_tolerance",
		} {
			if value, ok := req.Input[field]; ok && value != nil {
				body[field] = value
			}
		}
		if req.ActionID == "cronitor.update_monitor" && len(body) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "At least one monitor update field must be provided.")
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Cronitor", providers.APIKeyBasic(":"))
	if err != nil {
		return nil, err
	}
	call := providers.ProviderCall{
		Method: method,
		URL:    strings.TrimRight(e.baseURL, "/") + path,
		Headers: map[string]string{
			auth.HeaderName:    auth.HeaderValue,
			"Cronitor-Version": cronitorAPIVersion,
		},
	}
	if len(body) > 0 {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Cronitor returned invalid JSON")
	}
	if status < 200 || status >= 300 {
		message := cronitorErrorMessage(payload)
		if message == "" {
			message = fmt.Sprintf("Cronitor request failed with status %d", status)
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}

	switch req.ActionID {
	case "cronitor.list_monitors":
		if items, ok := payload.([]any); ok {
			return map[string]any{"monitors": items}, nil
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Cronitor monitors response is invalid")
		}
		monitors, ok := record["monitors"].([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Cronitor monitors response is missing monitors")
		}
		return map[string]any{"monitors": monitors}, nil
	case "cronitor.delete_monitor":
		result := map[string]any{"deleted": true}
		if record, ok := payload.(map[string]any); ok {
			result["monitor"] = record
		}
		return result, nil
	default:
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Cronitor monitor response is not an object")
		}
		return map[string]any{"monitor": record}, nil
	}
}

func cronitorOneOf(value string, allowed ...string) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}

func cronitorErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		if text, ok := payload.(string); ok {
			return strings.TrimSpace(text)
		}
		return ""
	}
	if errorRecord, ok := record["error"].(map[string]any); ok {
		if message, ok := errorRecord["message"].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}
	for _, key := range []string{"detail", "message"} {
		if message, ok := record[key].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}
	for _, value := range record {
		if items, ok := value.([]any); ok && len(items) > 0 {
			if message, ok := items[0].(string); ok && strings.TrimSpace(message) != "" {
				return strings.TrimSpace(message)
			}
		}
	}
	return ""
}
