package ai

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	orcarouterAPIBaseURL       = "https://api.orcarouter.ai/v1"
	orcarouterAnthropicVersion = "2023-06-01"
)

type orcarouterExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOrcarouterExecutor() *orcarouterExecutor {
	return &orcarouterExecutor{client: http.DefaultClient, baseURL: orcarouterAPIBaseURL}
}

func (e *orcarouterExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "OrcaRouter", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	var path string
	var body any
	headers := map[string]string{"Authorization": auth.HeaderValue}
	switch req.ActionID {
	case "orcarouter.list_models":
		path = "/models"
	case "orcarouter.create_chat_completion":
		if req.Input["stream"] == true {
			return nil, contract.Errorf(contract.ErrInvalidInput, "stream=true is not supported by connector actions.")
		}
		method, path, body = http.MethodPost, "/chat/completions", orcarouterCompactBody(req.Input)
	case "orcarouter.create_message":
		if req.Input["stream"] == true {
			return nil, contract.Errorf(contract.ErrInvalidInput, "stream=true is not supported by connector actions.")
		}
		method, path, body = http.MethodPost, "/messages", orcarouterCompactBody(req.Input)
		headers["anthropic-version"] = orcarouterAnthropicVersion
	case "orcarouter.create_embeddings":
		method, path, body = http.MethodPost, "/embeddings", orcarouterCompactBody(req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := orcarouterErrorMessage(payload)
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

	return payload, nil
}

func orcarouterCompactBody(input map[string]any) map[string]any {
	body := make(map[string]any, len(input))
	for key, value := range input {
		if value != nil {
			body[key] = value
		}
	}

	return body
}

func orcarouterErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if nested, ok := record["error"].(map[string]any); ok {
		if message, ok := nested["message"].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}
	if message, ok := record["message"].(string); ok && strings.TrimSpace(message) != "" {
		return strings.TrimSpace(message)
	}

	return ""
}
