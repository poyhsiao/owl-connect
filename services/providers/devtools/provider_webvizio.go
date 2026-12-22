package devtools

import (
	"context"
	"math"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const webvizioAPIBaseURL = "https://app.webvizio.com/api/v1"

// webvizioExecutor implements the Webvizio webhook subscription actions.
type webvizioExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWebvizioExecutor() *webvizioExecutor {
	return &webvizioExecutor{client: http.DefaultClient, baseURL: webvizioAPIBaseURL}
}

func (e *webvizioExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Webvizio", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	call := providers.ProviderCall{Headers: map[string]string{auth.HeaderName: auth.HeaderValue}}
	create := true
	var webhookID int
	switch req.ActionID {
	case "webvizio.create_rest_hook_subscription":
		webhookURL, err := providers.ProviderInputString(req.Input, "url")
		if err != nil {
			return nil, err
		}
		event, err := providers.ProviderInputString(req.Input, "event")
		if err != nil {
			return nil, err
		}
		call.Method = http.MethodPost
		call.URL = e.baseURL + "/webhook"
		call.Body = map[string]any{"url": webhookURL, "event": event}
	case "webvizio.delete_rest_hook_subscription":
		id, err := webvizioWebhookID(req.Input["id"])
		if err != nil {
			return nil, err
		}
		webhookID = id
		create = false
		call.Method = http.MethodDelete
		call.URL = e.baseURL + "/webhook/" + strconv.Itoa(id)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, err
	}
	payload := webvizioPayload(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, webvizioErrorMessage(payload, status))
	}
	if !create {
		return map[string]any{"deleted": true, "id": webhookID}, nil
	}

	id, err := webvizioResponseID(payload)
	if err != nil {
		return nil, err
	}
	body := call.Body.(map[string]any)

	return map[string]any{"id": id, "event": body["event"], "url": body["url"]}, nil
}

func webvizioPayload(raw []byte) any {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return strings.TrimSpace(string(raw))
	}

	return value
}

func webvizioErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	if record, ok := payload.(map[string]any); ok {
		for _, field := range []string{"message", "error", "errorMessage"} {
			if message, ok := record[field].(string); ok && message != "" {
				return message
			}
		}
	}

	return "Webvizio request failed with status " + http.StatusText(status)
}

func webvizioResponseID(payload any) (int, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return 0, contract.Errorf(contract.ErrProviderRequest, "Webvizio returned an invalid webhook ID.")
	}
	switch id := record["id"].(type) {
	case float64:
		if id != math.Trunc(id) || id <= 0 {
			break
		}

		return int(id), nil
	case string:
		parsed, err := strconv.Atoi(id)
		if err == nil && parsed > 0 {
			return parsed, nil
		}
	}

	return 0, contract.Errorf(contract.ErrProviderRequest, "Webvizio returned an invalid webhook ID.")
}

func webvizioWebhookID(value any) (int, error) {
	switch id := value.(type) {
	case float64:
		if id == math.Trunc(id) && id > 0 {
			return int(id), nil
		}
	case int:
		if id > 0 {
			return id, nil
		}
	case string:
		parsed, err := strconv.Atoi(id)
		if err == nil && parsed > 0 {
			return parsed, nil
		}
	}

	return 0, contract.Errorf(contract.ErrInvalidInput, "id must be a positive integer.")
}
