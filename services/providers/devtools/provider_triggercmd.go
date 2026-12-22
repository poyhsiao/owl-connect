package devtools

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const triggercmdAPIBaseURL = "https://www.triggercmd.com"

// triggercmdExecutor implements the TRIGGERcmd command listing and triggering actions.
type triggercmdExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTriggercmdExecutor() *triggercmdExecutor {
	return &triggercmdExecutor{client: http.DefaultClient, baseURL: triggercmdAPIBaseURL}
}

func (e *triggercmdExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "TRIGGERcmd", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	call := providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL + "/api/command/list",
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	switch req.ActionID {
	case "triggercmd.list_commands":
	case "triggercmd.trigger_command":
		body := map[string]any{}
		for _, field := range []string{"computer", "trigger", "params"} {
			if value, exists := req.Input[field]; exists && value != nil {
				body[field] = value
			}
		}
		call.URL = e.baseURL + "/api/run/trigger"
		call.Body = body
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	var responseHeaders http.Header
	call.ResponseHeader = &responseHeaders
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, err
	}

	payload, err := triggercmdPayload(raw, responseHeaders.Get("content-type"))
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, triggercmdErrorMessage(payload, status))
	}

	record, ok := payload.(map[string]any)
	if req.ActionID == "triggercmd.list_commands" {
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "TRIGGERcmd returned an invalid response.")
		}
		if _, ok := record["records"].([]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "TRIGGERcmd returned an invalid command list.")
		}

		return record, nil
	}
	if ok {
		return record, nil
	}
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return map[string]any{"message": strings.TrimSpace(text)}, nil
	}

	return nil, contract.Errorf(contract.ErrProviderRequest, "TRIGGERcmd returned an invalid trigger response.")
}

func triggercmdPayload(raw []byte, contentType string) (any, error) {
	if strings.Contains(contentType, "application/json") {
		value, err := providers.ProviderJSONValue(raw)
		if err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "TRIGGERcmd returned an invalid JSON response.")
		}
		if value == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "TRIGGERcmd returned an invalid JSON response.")
		}

		return value, nil
	}

	return strings.TrimSpace(string(raw)), nil
}

func triggercmdErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && text != "" {
		return text
	}
	if record, ok := payload.(map[string]any); ok {
		for _, field := range []string{"message", "error"} {
			if message, ok := record[field].(string); ok && strings.TrimSpace(message) != "" {
				return strings.TrimSpace(message)
			}
		}
	}

	return "TRIGGERcmd request failed with status " + http.StatusText(status)
}
