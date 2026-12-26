package ai

import (
	"context"
	"net/http"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	opperAPIBaseURL          = "https://api.opper.ai/v3/compat"
	opperAnthropicAPIVersion = "2023-06-01"
	opperInferenceTimeout    = 300 * time.Second
)

type opperExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOpperExecutor() *opperExecutor {
	return &opperExecutor{client: http.DefaultClient, baseURL: opperAPIBaseURL}
}

func (e *opperExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Opper", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	var path string
	var body any
	headers := map[string]string{"Authorization": auth.HeaderValue}
	switch req.ActionID {
	case "opper.list_models":
		path = "/models"
	case "opper.create_chat_completion":
		if req.Input["stream"] == true {
			return nil, contract.Errorf(contract.ErrInvalidInput, "stream=true is not supported by connector actions.")
		}
		method, path, body = http.MethodPost, "/chat/completions", opperCompactBody(req.Input)
	case "opper.create_message":
		if req.Input["stream"] == true {
			return nil, contract.Errorf(contract.ErrInvalidInput, "stream=true is not supported by connector actions.")
		}
		method, path, body = http.MethodPost, "/v1/messages", opperCompactBody(req.Input)
		headers["anthropic-version"] = opperAnthropicAPIVersion
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}

	call := providers.ProviderCall{
		Method:  method,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Body:    body,
		Headers: headers,
	}
	if body != nil {
		call.Timeout = opperInferenceTimeout
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := opperErrorMessage(payload)
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		if message == "" {
			message = http.StatusText(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Opper response must be an object.")
	}
	if path == "/models" {
		if _, ok := record["data"].([]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Opper returned a malformed model list.")
		}
	}

	return record, nil
}

func opperCompactBody(input map[string]any) map[string]any {
	body := make(map[string]any, len(input))
	for key, value := range input {
		if value != nil {
			body[key] = value
		}
	}

	return body
}

func opperErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if nested, ok := record["error"].(map[string]any); ok {
		if message, ok := nested["message"].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}
	if message, ok := record["error"].(string); ok && strings.TrimSpace(message) != "" {
		return strings.TrimSpace(message)
	}
	if message, ok := record["message"].(string); ok && strings.TrimSpace(message) != "" {
		return strings.TrimSpace(message)
	}

	return ""
}
