package devtools

import (
	"bytes"
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const logsnagDefaultBaseURL = "https://api.logsnag.com/v1"

// logsnagExecutor implements the LogSnag event, user, and insight actions.
type logsnagExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLogsnagExecutor() *logsnagExecutor {
	return &logsnagExecutor{client: http.DefaultClient, baseURL: logsnagDefaultBaseURL}
}

func (e *logsnagExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "LogSnag", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var method, path string
	switch req.ActionID {
	case "logsnag.publish_event":
		method, path = http.MethodPost, "/log"
	case "logsnag.identify_user":
		method, path = http.MethodPost, "/identify"
	case "logsnag.publish_insight":
		method, path = http.MethodPost, "/insight"
	case "logsnag.mutate_insight":
		method, path = http.MethodPatch, "/insight"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if err := logsnagValidateInput(req.ActionID, req.Input); err != nil {
		return nil, err
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "content-type": "application/json"}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: e.baseURL + path, Body: req.Input, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	message := logsnagErrorMessage(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	result := map[string]any{"ok": true, "status": status}
	if len(bytes.TrimSpace(raw)) > 0 {
		payload, err := providers.ProviderJSONValue(raw)
		if err != nil {
			result["payload"] = string(bytes.TrimSpace(raw))
		} else {
			result["payload"] = payload
		}
	}

	return result, nil
}

func logsnagValidateInput(action string, input map[string]any) error {
	required := []string{"project"}
	switch action {
	case "logsnag.publish_event":
		required = append(required, "channel", "event")
	case "logsnag.identify_user":
		required = append(required, "user_id", "properties")
	case "logsnag.publish_insight", "logsnag.mutate_insight":
		required = append(required, "title", "value")
	}
	for _, name := range required {
		switch name {
		case "properties":
			if _, ok := input[name].(map[string]any); !ok {
				return contract.Errorf(contract.ErrInvalidInput, "properties must be an object.")
			}
		case "value":
			text, ok := input[name].(string)
			if ok && strings.TrimSpace(text) != "" {
				continue
			}
			if _, present, err := providers.ProviderOptionalNumber(input, name); err == nil && present {
				continue
			}
			return contract.Errorf(contract.ErrInvalidInput, "value must be a non-empty string or number.")
		default:
			if _, err := providers.ProviderInputString(input, name); err != nil {
				return err
			}
		}
	}
	if parser := providers.ProviderOptionalString(input, "parser"); parser != "" {
		switch parser {
		case "markdown", "text":
		default:
			return contract.Errorf(contract.ErrInvalidInput, "parser must be markdown or text.")
		}
	}

	return nil
}

func logsnagErrorMessage(raw []byte) string {
	object, err := providers.ProviderJSONObject(raw, "LogSnag")
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	for _, key := range []string{"message", "error", "detail"} {
		if text := providers.ProviderStringOrEmpty(object[key]); text != "" {
			return text
		}
	}

	return ""
}
