package ai

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	deepseekAPIBaseURL          = "https://api.deepseek.com"
	deepseekAnthropicAPIBaseURL = "https://api.deepseek.com/anthropic"
)

type deepseekExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDeepseekExecutor() *deepseekExecutor {
	return &deepseekExecutor{client: http.DefaultClient, baseURL: deepseekAPIBaseURL}
}

var deepseekActionNames = map[string]bool{
	"deepseek.search":                   true,
	"deepseek.fetch":                    true,
	"deepseek.list_models":              true,
	"deepseek.get_user_balance":         true,
	"deepseek.create_chat_completion":   true,
	"deepseek.create_anthropic_message": true,
}

func (e *deepseekExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !deepseekActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "DeepSeek", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method, path := http.MethodGet, ""
	var body any
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	switch req.ActionID {
	case "deepseek.search":
		if _, err := providers.ProviderInputString(req.Input, "query"); err != nil {
			return nil, err
		}
		method, path, body = http.MethodPost, "/v1/tools/search", req.Input
	case "deepseek.fetch":
		rawURL, err := providers.ProviderInputString(req.Input, "url")
		if err != nil {
			return nil, err
		}
		parsed, err := url.Parse(rawURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "url must be an HTTP or HTTPS URL with a host and no username or password.")
		}
		method, path, body = http.MethodPost, "/v1/tools/fetch", req.Input
	case "deepseek.list_models":
		path = "/models"
	case "deepseek.get_user_balance":
		path = "/user/balance"
	case "deepseek.create_chat_completion":
		if req.Input["stream"] == true {
			return nil, contract.Errorf(contract.ErrInvalidInput, "stream=true is not supported by connector actions.")
		}
		if _, err := providers.ProviderInputString(req.Input, "model"); err != nil {
			return nil, err
		}
		if messages, ok := req.Input["messages"].([]any); !ok || len(messages) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "messages must be a non-empty array.")
		}
		method, path, body = http.MethodPost, "/chat/completions", deepseekCompact(req.Input)
	case "deepseek.create_anthropic_message":
		if req.Input["stream"] == true {
			return nil, contract.Errorf(contract.ErrInvalidInput, "stream=true is not supported by connector actions.")
		}
		if _, err := providers.ProviderInputString(req.Input, "model"); err != nil {
			return nil, err
		}
		if _, ok, err := providers.ProviderOptionalInt(req.Input, "max_tokens"); err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "max_tokens must be an integer.")
		}
		if messages, ok := req.Input["messages"].([]any); !ok || len(messages) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "messages must be a non-empty array.")
		}
		method, path, body = http.MethodPost, "/anthropic/v1/messages", deepseekCompact(req.Input)
		headers = map[string]string{"x-api-key": secret}
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: e.baseURL + path, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		payload, _ := providers.ProviderJSONValue(raw)
		message := deepseekErrorMessage(payload)
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	return payload, nil
}

func deepseekCompact(input map[string]any) map[string]any {
	result := make(map[string]any, len(input))
	for key, value := range input {
		if value != nil {
			result[key] = value
		}
	}

	return result
}

func deepseekErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if nested, ok := record["error"].(map[string]any); ok {
		if message, ok := nested["message"].(string); ok && message != "" {
			return message
		}
	}
	if message, ok := record["message"].(string); ok && message != "" {
		return message
	}
	if message, ok := record["error"].(string); ok {
		return message
	}

	return ""
}
